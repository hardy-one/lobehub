use lobe_worker::config::{
    DEFAULT_MAX_COLLAB_BLOCK_JSON_BYTES, DEFAULT_MAX_COLLAB_MARKDOWN_BYTES,
    DEFAULT_MAX_COLLAB_SNAPSHOT_BYTES, DEFAULT_MAX_COLLAB_STATE_VECTOR_BYTES,
    DEFAULT_MAX_COLLAB_UPDATES, DEFAULT_MAX_COLLAB_UPDATE_BYTES,
};
use lobe_worker::{parse_config, CliOutcome, WorkerConfig};

fn run_config(args: Vec<String>) -> WorkerConfig {
    match parse_config(args).expect("configuration should parse") {
        CliOutcome::Run(config) => *config,
        CliOutcome::Help(_) => panic!("expected run configuration, got help"),
    }
}

#[test]
fn collab_limits_are_configurable_from_env_and_cli() {
    let defaults = WorkerConfig::default();
    assert_eq!(
        defaults.max_collab_markdown_bytes,
        DEFAULT_MAX_COLLAB_MARKDOWN_BYTES
    );
    assert_eq!(
        defaults.max_collab_block_json_bytes,
        DEFAULT_MAX_COLLAB_BLOCK_JSON_BYTES
    );
    assert_eq!(
        defaults.max_collab_update_bytes,
        DEFAULT_MAX_COLLAB_UPDATE_BYTES
    );
    assert_eq!(
        defaults.max_collab_snapshot_bytes,
        DEFAULT_MAX_COLLAB_SNAPSHOT_BYTES
    );
    assert_eq!(defaults.max_collab_updates, DEFAULT_MAX_COLLAB_UPDATES);
    assert_eq!(
        defaults.max_collab_state_vector_bytes,
        DEFAULT_MAX_COLLAB_STATE_VECTOR_BYTES
    );

    let env_vars = [
        ("LOBE_WORKER_MAX_COLLAB_MARKDOWN_BYTES", "101"),
        ("LOBE_WORKER_MAX_COLLAB_BLOCK_JSON_BYTES", "102"),
        ("LOBE_WORKER_MAX_COLLAB_UPDATE_BYTES", "103"),
        ("LOBE_WORKER_MAX_COLLAB_SNAPSHOT_BYTES", "104"),
        ("LOBE_WORKER_MAX_COLLAB_UPDATES", "105"),
        ("LOBE_WORKER_MAX_COLLAB_STATE_VECTOR_BYTES", "106"),
    ];
    for (name, value) in env_vars {
        std::env::set_var(name, value);
    }
    let from_env = run_config(Vec::new());
    for (name, _) in env_vars {
        std::env::remove_var(name);
    }
    assert_eq!(from_env.max_collab_markdown_bytes, 101);
    assert_eq!(from_env.max_collab_block_json_bytes, 102);
    assert_eq!(from_env.max_collab_update_bytes, 103);
    assert_eq!(from_env.max_collab_snapshot_bytes, 104);
    assert_eq!(from_env.max_collab_updates, 105);
    assert_eq!(from_env.max_collab_state_vector_bytes, 106);

    let cli = [
        "--max-collab-markdown-bytes",
        "201",
        "--max-collab-block-json-bytes",
        "202",
        "--max-collab-update-bytes",
        "203",
        "--max-collab-snapshot-bytes",
        "204",
        "--max-collab-updates",
        "205",
        "--max-collab-state-vector-bytes",
        "206",
    ]
    .map(String::from);
    let from_cli = run_config(cli.to_vec());
    assert_eq!(from_cli.max_collab_markdown_bytes, 201);
    assert_eq!(from_cli.max_collab_block_json_bytes, 202);
    assert_eq!(from_cli.max_collab_update_bytes, 203);
    assert_eq!(from_cli.max_collab_snapshot_bytes, 204);
    assert_eq!(from_cli.max_collab_updates, 205);
    assert_eq!(from_cli.max_collab_state_vector_bytes, 206);

    let error = match parse_config(["--max-collab-updates".to_owned(), "0".to_owned()]) {
        Err(error) => error,
        Ok(_) => panic!("zero collab update count should be rejected"),
    };
    assert!(error.contains("max_collab_updates"));
}
