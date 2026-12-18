mod common;

use std::collections::HashSet;
use std::time::Duration;

use common::{count_outbox, insert_outbox, outbox_row, TestDatabase};
use lobe_fts_sync::outbox::NewItem;
use lobe_fts_sync::{Entity, Failure, Outbox, OutboxConfig};
use sqlx::Row;

fn fast_expiry_config(max_attempts: i32) -> OutboxConfig {
    OutboxConfig {
        lease_duration: Duration::from_millis(120),
        max_attempts,
        backoff_base: Duration::ZERO,
        backoff_cap: Duration::ZERO,
    }
}

async fn seconds_until_available(db: &TestDatabase, document_id: &str) -> f64 {
    sqlx::query_scalar(
        "SELECT EXTRACT(EPOCH FROM (available_at - now()))::double precision FROM fts_search_sync_outbox WHERE document_id = $1",
    )
    .bind(document_id)
    .fetch_one(&db.pool)
    .await
    .expect("read available_at delta")
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_claim_orders_by_priority_available_at_and_caps_at_100() {
    let db = TestDatabase::create().await;
    let outbox = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();

    for index in 0..105 {
        let document_id = format!("doc-{index:03}");
        insert_outbox(&db.pool, "agents", &document_id, 10).await;
    }
    let destructive_revision = insert_outbox(&db.pool, "agents", "destructive", 0).await;

    let claimed = outbox.claim(200).await.unwrap();
    assert_eq!(claimed.len(), 100, "claim must be capped at 100 rows");
    assert_eq!(claimed[0].document_id, "destructive");
    assert_eq!(claimed[0].revision, destructive_revision);
    assert_eq!(claimed[0].priority, 0);

    let remaining_ids: Vec<&str> = claimed[1..]
        .iter()
        .map(|work| work.document_id.as_str())
        .collect();
    let expected_ids: Vec<String> = (0..99).map(|index| format!("doc-{index:03}")).collect();
    assert_eq!(
        remaining_ids,
        expected_ids.iter().map(String::as_str).collect::<Vec<_>>()
    );

    for pair in claimed.windows(2) {
        let ordered = (pair[0].priority, pair[0].available_at, pair[0].revision)
            <= (pair[1].priority, pair[1].available_at, pair[1].revision);
        assert!(
            ordered,
            "claim order must be priority, available_at, revision"
        );
    }
    for work in &claimed {
        let row = outbox_row(&db.pool, "agents", &work.document_id).await;
        assert!(row.locked, "claimed row must be leased");
        assert!(!row.dead);
    }

    let second = outbox.claim(200).await.unwrap();
    assert_eq!(second.len(), 6);
    let all_ids: HashSet<String> = claimed
        .iter()
        .chain(second.iter())
        .map(|work| work.document_id.clone())
        .collect();
    assert_eq!(all_ids.len(), 106, "two claims must not duplicate rows");
    assert!(outbox.claim(200).await.unwrap().is_empty());
    assert!(!outbox.has_actionable_work().await.unwrap());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_lease_is_exclusive_for_concurrent_consumers() {
    let db = TestDatabase::create().await;
    for index in 0..200 {
        insert_outbox(&db.pool, "agents", &format!("concurrent-{index:03}"), 10).await;
    }
    let first = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();
    let second = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();

    let (left, right) = tokio::join!(first.claim(100), second.claim(100));
    let left = left.unwrap();
    let right = right.unwrap();
    assert_eq!(left.len() + right.len(), 200);
    let mut keys = HashSet::new();
    for work in left.iter().chain(right.iter()) {
        assert!(keys.insert(work.id.clone()), "a row was leased twice");
        assert_eq!(work.attempts, 0);
        let row = outbox_row(&db.pool, "agents", &work.document_id).await;
        assert!(row.locked);
    }
    assert!(first.claim(100).await.unwrap().is_empty());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_expired_lease_is_reclaimed_then_dead_lettered() {
    let db = TestDatabase::create().await;
    let outbox = Outbox::new(db.pool.clone(), fast_expiry_config(3)).unwrap();
    insert_outbox(&db.pool, "agents", "expiring", 10).await;

    let first = outbox.claim(10).await.unwrap();
    assert_eq!(first.len(), 1);
    assert_eq!(first[0].attempts, 0);
    let original_token = first[0].lease_token.clone();
    let original_revision = first[0].revision;

    tokio::time::sleep(Duration::from_millis(180)).await;
    // Claiming expired leases re-queues them; the same statement excludes them from candidates.
    assert!(outbox.claim(10).await.unwrap().is_empty());
    let requeued = outbox_row(&db.pool, "agents", "expiring").await;
    assert_eq!(requeued.attempts, 1);
    assert!(!requeued.locked);
    assert!(!requeued.dead);
    assert!(requeued
        .last_error
        .contains("FTS search sync lease expired before settlement"));

    let second = outbox.claim(10).await.unwrap();
    assert_eq!(second.len(), 1);
    assert_eq!(second[0].attempts, 1);
    assert_eq!(second[0].revision, original_revision);
    assert_ne!(second[0].lease_token, original_token);

    tokio::time::sleep(Duration::from_millis(180)).await;
    assert!(outbox.claim(10).await.unwrap().is_empty());
    let second_requeued = outbox_row(&db.pool, "agents", "expiring").await;
    assert_eq!(second_requeued.attempts, 2);
    let third = outbox.claim(10).await.unwrap();
    assert_eq!(third.len(), 1);
    assert_eq!(third[0].attempts, 2);

    tokio::time::sleep(Duration::from_millis(180)).await;
    assert!(outbox.claim(10).await.unwrap().is_empty());
    let dead = outbox_row(&db.pool, "agents", "expiring").await;
    assert!(dead.dead, "attempts reaching max_attempts must dead-letter");
    assert_eq!(dead.attempts, 3);
    assert!(!dead.locked);
    assert!(!outbox.has_actionable_work().await.unwrap());
    assert!(outbox.has_dead_letters().await.unwrap());
    let letters = outbox.dead_letters(10).await.unwrap();
    assert_eq!(letters.len(), 1);
    assert_eq!(letters[0].document_id, "expiring");
    assert_eq!(letters[0].attempts, 3);
    assert!(letters[0].last_error.contains("lease expired"));
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_ack_and_release_are_fenced_by_lease_token_and_revision() {
    let db = TestDatabase::create().await;
    let outbox = Outbox::new(db.pool.clone(), fast_expiry_config(10)).unwrap();
    insert_outbox(&db.pool, "agents", "fenced", 10).await;

    let first = outbox.claim(10).await.unwrap();
    let stale = first[0].clone();

    let mut bad_token = stale.clone();
    bad_token.lease_token = "0".to_string();
    assert_eq!(outbox.acknowledge_many(&[bad_token]).await.unwrap(), 0);
    let mut bad_revision = stale.clone();
    bad_revision.revision += 1;
    assert_eq!(outbox.acknowledge_many(&[bad_revision]).await.unwrap(), 0);
    assert_eq!(count_outbox(&db.pool).await, 1);

    tokio::time::sleep(Duration::from_millis(180)).await;
    assert!(outbox.claim(10).await.unwrap().is_empty());
    let second = outbox.claim(10).await.unwrap();
    assert_eq!(second.len(), 1);
    assert_ne!(second[0].lease_token, stale.lease_token);
    assert_eq!(second[0].revision, stale.revision);

    // Stale worker settlement is fenced after takeover.
    assert_eq!(
        outbox
            .acknowledge_many(std::slice::from_ref(&stale))
            .await
            .unwrap(),
        0
    );
    assert_eq!(
        outbox
            .release_many(std::slice::from_ref(&stale))
            .await
            .unwrap(),
        0
    );
    assert_eq!(count_outbox(&db.pool).await, 1);

    // Current lease holder can release, then the exact stale release is fenced.
    assert_eq!(outbox.release_many(&second).await.unwrap(), 1);
    let released = outbox_row(&db.pool, "agents", "fenced").await;
    assert!(!released.locked);
    assert_eq!(released.attempts, 1, "release must not count an attempt");
    assert_eq!(outbox.release_many(&second).await.unwrap(), 0);

    let third = outbox.claim(10).await.unwrap();
    assert_eq!(third.len(), 1);
    assert_eq!(third[0].attempts, 1);
    assert_eq!(outbox.acknowledge_many(&third).await.unwrap(), 1);
    assert_eq!(count_outbox(&db.pool).await, 0);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_fail_many_backs_off_caps_dead_letters_and_truncates_errors() {
    let db = TestDatabase::create().await;
    let config = OutboxConfig {
        lease_duration: Duration::from_secs(300),
        max_attempts: 3,
        backoff_base: Duration::from_secs(1),
        backoff_cap: Duration::from_secs(5),
    };
    let outbox = Outbox::new(db.pool.clone(), config).unwrap();
    insert_outbox(&db.pool, "agents", "transient-first", 10).await;
    insert_outbox(&db.pool, "agents", "transient-final", 10).await;
    insert_outbox(&db.pool, "agents", "permanent", 10).await;
    insert_outbox(&db.pool, "agents", "long-error", 10).await;
    sqlx::query(
        "UPDATE fts_search_sync_outbox SET attempts = 2 WHERE document_id = 'transient-final'",
    )
    .execute(&db.pool)
    .await
    .unwrap();
    let permanent_available_at: time::OffsetDateTime = sqlx::query_scalar(
        "SELECT available_at FROM fts_search_sync_outbox WHERE document_id = 'permanent'",
    )
    .fetch_one(&db.pool)
    .await
    .unwrap();

    let claimed = outbox.claim(10).await.unwrap();
    assert_eq!(claimed.len(), 4);
    let by_document = |document_id: &str| {
        claimed
            .iter()
            .find(|work| work.document_id == document_id)
            .unwrap()
            .clone()
    };
    let long_message = "x".repeat(3000);
    let result = outbox
        .fail_many(&[
            Failure {
                work: by_document("transient-first"),
                error: "timeout".to_string(),
                permanent: false,
            },
            Failure {
                work: by_document("transient-final"),
                error: "timeout".to_string(),
                permanent: false,
            },
            Failure {
                work: by_document("permanent"),
                error: "mapping rejected".to_string(),
                permanent: true,
            },
            Failure {
                work: by_document("long-error"),
                error: long_message,
                permanent: false,
            },
        ])
        .await
        .unwrap();
    assert_eq!(result.updated, 4);
    assert_eq!(result.dead, 2);

    let first = outbox_row(&db.pool, "agents", "transient-first").await;
    assert_eq!(first.attempts, 1);
    assert!(!first.dead);
    assert!(!first.locked);
    assert_eq!(first.last_error, "timeout");
    let first_delay = seconds_until_available(&db, "transient-first").await;
    assert!(
        (0.5..=1.5).contains(&first_delay),
        "delay was {first_delay}"
    );

    let final_attempt = outbox_row(&db.pool, "agents", "transient-final").await;
    assert_eq!(final_attempt.attempts, 3);
    assert!(final_attempt.dead, "max_attempts must dead-letter");
    let final_delay = seconds_until_available(&db, "transient-final").await;
    assert!(
        (3.5..=4.5).contains(&final_delay),
        "2^2=4s delay was {final_delay}"
    );

    let permanent = outbox_row(&db.pool, "agents", "permanent").await;
    assert_eq!(permanent.attempts, 1);
    assert!(permanent.dead);
    assert_eq!(permanent.last_error, "mapping rejected");
    let permanent_after: time::OffsetDateTime = sqlx::query_scalar(
        "SELECT available_at FROM fts_search_sync_outbox WHERE document_id = 'permanent'",
    )
    .fetch_one(&db.pool)
    .await
    .unwrap();
    assert_eq!(
        permanent_after, permanent_available_at,
        "permanent failure must not move available_at"
    );

    let long_row = outbox_row(&db.pool, "agents", "long-error").await;
    assert_eq!(long_row.last_error.chars().count(), 2000);
    assert!(outbox.has_dead_letters().await.unwrap());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_enqueue_coalesces_revives_dead_rows_and_rejects_bad_items() {
    let db = TestDatabase::create().await;
    let outbox = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();
    let inserted = outbox
        .enqueue(&[
            NewItem {
                entity: "agents".to_string(),
                document_id: "enqueued".to_string(),
                priority: 10,
            },
            NewItem {
                entity: "agents".to_string(),
                document_id: "enqueued".to_string(),
                priority: 0,
            },
        ])
        .await
        .unwrap();
    assert_eq!(inserted, 1);
    let initial = outbox_row(&db.pool, "agents", "enqueued").await;
    assert_eq!(
        initial.priority, 0,
        "coalesced enqueue keeps the lowest priority"
    );

    let claimed = outbox.claim(10).await.unwrap();
    outbox
        .fail_many(&[Failure {
            work: claimed[0].clone(),
            error: "poison".to_string(),
            permanent: true,
        }])
        .await
        .unwrap();
    let dead = outbox_row(&db.pool, "agents", "enqueued").await;
    assert!(dead.dead);

    outbox
        .enqueue(&[NewItem {
            entity: "agents".to_string(),
            document_id: "enqueued".to_string(),
            priority: 10,
        }])
        .await
        .unwrap();
    let revived = outbox_row(&db.pool, "agents", "enqueued").await;
    assert!(!revived.dead);
    assert_eq!(revived.attempts, 0);
    assert_eq!(revived.last_error, "");
    assert_eq!(revived.priority, 0);
    assert!(revived.revision > dead.revision);

    assert!(outbox
        .enqueue(&[NewItem {
            entity: String::new(),
            document_id: "missing-entity".to_string(),
            priority: 10,
        }])
        .await
        .is_err());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_revision_fence_waits_for_writers_and_reads_committed_boundaries() {
    let db = TestDatabase::create().await;
    let outbox = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();
    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .unwrap();
    outbox.assert_capture_infrastructure().await.unwrap();

    let first_revision = outbox
        .reserve_revision_with_write_fence(&[Entity::Agents])
        .await
        .unwrap();
    let second_revision = outbox
        .reserve_revision_with_write_fence(&[Entity::Agents])
        .await
        .unwrap();
    assert!(first_revision >= 1);
    assert!(second_revision > first_revision);

    let mut holder = db.pool.begin().await.unwrap();
    sqlx::query("LOCK TABLE public.agents IN ROW EXCLUSIVE MODE")
        .execute(&mut *holder)
        .await
        .unwrap();
    let contender = outbox.clone();
    let task = tokio::spawn(async move {
        contender
            .reserve_revision_with_write_fence(&[Entity::Agents])
            .await
    });
    tokio::time::sleep(Duration::from_millis(250)).await;
    assert!(
        !task.is_finished(),
        "reserve_revision_with_write_fence must wait for the SHARE lock"
    );
    holder.commit().await.unwrap();
    let third_revision = task.await.unwrap().unwrap();
    assert!(third_revision > second_revision);
    assert!(
        outbox.read_high_water_revision().await.unwrap() >= third_revision,
        "high-water revision must include the reservation"
    );
    assert!(
        outbox
            .read_committed_revision_boundary(&[Entity::Agents])
            .await
            .unwrap()
            >= third_revision
    );

    sqlx::query("DELETE FROM fts_search_sync_capture_version")
        .execute(&db.pool)
        .await
        .unwrap();
    assert!(outbox.assert_capture_infrastructure().await.is_err());
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_rejects_invalid_config_and_malformed_settlements() {
    let db = TestDatabase::create().await;
    assert!(Outbox::new(
        db.pool.clone(),
        OutboxConfig {
            lease_duration: Duration::ZERO,
            ..OutboxConfig::default()
        }
    )
    .is_err());
    assert!(Outbox::new(
        db.pool.clone(),
        OutboxConfig {
            max_attempts: 0,
            ..OutboxConfig::default()
        }
    )
    .is_err());
    assert!(Outbox::new(
        db.pool.clone(),
        OutboxConfig {
            backoff_base: Duration::from_secs(10),
            backoff_cap: Duration::from_secs(1),
            ..OutboxConfig::default()
        }
    )
    .is_err());

    let outbox = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();
    insert_outbox(&db.pool, "agents", "malformed", 10).await;
    let mut claimed = outbox.claim(10).await.unwrap();
    claimed[0].lease_token.clear();
    assert!(outbox.acknowledge_many(&claimed).await.is_err());
    assert!(outbox.release_many(&claimed).await.is_err());
    assert!(outbox
        .fail_many(&[Failure {
            work: claimed[0].clone(),
            error: "bad".to_string(),
            permanent: false,
        }])
        .await
        .is_err());

    db.pool.close().await;
    assert!(
        outbox.claim(10).await.is_err(),
        "closed/disconnected database must surface an error"
    );
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn outbox_stats_report_entity_counters_and_revision_lag() {
    let db = TestDatabase::create().await;
    let outbox = Outbox::new(db.pool.clone(), fast_expiry_config(5)).unwrap();
    insert_outbox(&db.pool, "topics", "dead", 0).await;
    let in_flight_revision = insert_outbox(&db.pool, "agents", "in-flight", 10).await;
    insert_outbox(&db.pool, "agents", "ready", 10).await;

    let claimed = outbox.claim(2).await.unwrap();
    assert_eq!(claimed.len(), 2);
    let dead_work = claimed
        .iter()
        .find(|work| work.document_id == "dead")
        .unwrap()
        .clone();
    outbox
        .fail_many(&[Failure {
            work: dead_work,
            error: "boom".to_string(),
            permanent: true,
        }])
        .await
        .unwrap();

    let stats = outbox.stats().await.unwrap();
    assert_eq!(stats.dead, 1);
    assert_eq!(stats.in_flight, 1);
    assert_eq!(stats.ready, 1);
    assert_eq!(stats.entities["agents"].in_flight, 1);
    assert_eq!(stats.entities["agents"].ready, 1);
    assert_eq!(stats.entities["topics"].dead, 1);
    assert!(stats.high_water_revision >= in_flight_revision);
    let oldest = stats.oldest_active_revision.expect("active revision");
    assert!(oldest <= in_flight_revision);
    assert_eq!(stats.revision_lag, stats.high_water_revision - oldest);
    assert!(stats.oldest_ready_age_seconds >= 0.0);
    db.cleanup().await;
}

#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn full_baseline_schema_outbox_shape_and_roundtrip() {
    let db = TestDatabase::create_empty().await;
    db.apply_full_baseline_schema().await;

    let columns: Vec<String> = sqlx::query(
        "SELECT column_name || ':' || data_type || ':' || is_nullable FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'fts_search_sync_outbox' ORDER BY ordinal_position",
    )
    .fetch_all(&db.pool)
    .await
    .unwrap()
    .into_iter()
    .map(|row| row.get::<String, _>(0))
    .collect();
    assert_eq!(columns.len(), 12, "baseline table must keep its 12 columns");
    assert_eq!(columns[3], "dead_at:timestamp with time zone:YES");
    assert_eq!(columns[9], "priority:smallint:NO");
    assert_eq!(columns[10], "revision:bigint:NO");

    let indexes: Vec<String> = sqlx::query_scalar(
        "SELECT indexname FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'fts_search_sync_outbox' ORDER BY indexname",
    )
    .fetch_all(&db.pool)
    .await
    .unwrap();
    assert_eq!(
        indexes,
        vec![
            "fts_search_sync_outbox_claim_idx",
            "fts_search_sync_outbox_dead_idx",
            "fts_search_sync_outbox_entity_document_id_unique",
            "fts_search_sync_outbox_lease_idx",
            "fts_search_sync_outbox_pkey",
        ]
    );

    sqlx::query("INSERT INTO fts_search_sync_capture_version (id, version) VALUES ('capture', 2)")
        .execute(&db.pool)
        .await
        .unwrap();
    let outbox = Outbox::new(db.pool.clone(), OutboxConfig::default()).unwrap();
    outbox.assert_capture_infrastructure().await.unwrap();
    insert_outbox(&db.pool, "agents", "baseline", 10).await;
    let claimed = outbox.claim(10).await.unwrap();
    assert_eq!(claimed.len(), 1);
    assert_eq!(outbox.acknowledge_many(&claimed).await.unwrap(), 1);
    assert_eq!(count_outbox(&db.pool).await, 0);
    println!(
        "[lobe-fts-sync test] full baseline schema roundtrip confirmed 12 columns and 5 indexes"
    );
    db.cleanup().await;
}
