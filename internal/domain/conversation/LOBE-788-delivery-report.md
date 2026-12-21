# LOBE-788 交付报告 — L3 conversation 域 H：Meetings/Speakers/Segments/Minutes

## 基线、分支与提交

- 任务：LOBE-788（父任务 LOBE-593）
- Worktree：`/home/hardy/Workspace/LobeHub/lobehub-native-conversation-meeting-h`
- 分支：`refactor/native-layer3-conversation-meeting-h`
- 基线：`3ee1fea7016cea7c231fcff6da820e811d728eed`（`refactor/native-backend`，已含 785 favorite/transfer API E）
- 实现提交：`e04d3d3ff4154f55c5f302d74187aa350055bae6`（gitmoji：`✨ feat(conversation): add meeting PG stores and ConnectRPC API (LOBE-788)`）
- 交付报告提交：本文件所在提交（见 `git log -1`）；未 push。
- 证据日志目录：`/home/hardy/Workspace/LobeHub/LOBE-788-evidence/`（01~05 原始输出）。

## 契约与实现映射

新增独立 `proto/lobehub/v1/conversation/meeting.proto`（不改已有 `conversation.proto` /
`channel.proto` / `channel_ops.proto`），定义 `MeetingService` 33 个 unary RPC；生成物
`gen/go`、`gen/rust`、`gen/ts` 随提交。既有 `ConversationService`（65 RPC）、
`TrashService`（6 RPC）、`ChannelService`（31 RPC）、`ChannelOpsService`（31 RPC）行为不变；
仅 `internal/domain/conversation/store/errors.go` 的 `conflictSentinels` 追加 Meeting 约束映射。

| 领域 | 冻结 schema 表 | core/store/app/api 文件 | 规则摘要 |
| --- | --- | --- | --- |
| Meetings | `meetings` | `core/meeting.go`；`store/meeting_{records,scope,store}.go`；`app/meeting_{ports,service}.go`；`api/meeting_{handler,mapping,errors}.go` | `CreateMeeting/GetMeeting/GetMeetingDetail/ListMeetings/UpdateMeeting/DeleteMeeting`；personal/workspace 可见性 + 活跃 workspace 成员围栏；creator-only 写；viewer/non-member 写 PermissionDenied；本地音频路径对非创建者脱敏；列表按 created_at DESC/id DESC 分页过滤 status/platform/visibility（默认 20，上限 100）；删除 FK CASCADE；`local_audio_path`/`audio_file_id` 附件互斥与音频类型/范围校验 |
| Lifecycle | `meetings.status/error/ended_at/duration_ms/audio_*` | `core/meeting.go`；`store/meeting_store.go` | `recording ⇄ paused → uploading → transcribing → summarizing → ready` 与 failed 守卫；`PauseMeeting/ResumeMeeting/FinishMeeting/AttachMeetingAudio/CompleteMeetingRefinement/StartMeetingRefine/CompleteMeetingRefine/FailMeetingRefine/StartMeetingMinutes/CompleteMeetingMinutes/FailMeetingMinutes`；非法迁移 FailedPrecondition；error JSONB code/stage 写入与重试清空；refine 全量替换 refine 片段保留 realtime |
| Speakers | `meeting_speakers` | `store/meeting_speaker_store.go` | `CreateMeetingSpeaker/GetMeetingSpeaker/ListMeetingSpeakers/UpdateMeetingSpeaker/DeleteMeetingSpeaker`；`(meeting_id,label)` 唯一 AlreadyExists；label trim 1..64，display_name 可 set/clear；分页按 created_at/label（默认 100，上限 500）；删除 FK SET NULL 清 segment.speaker_id；经 readable meeting 读取、creator-only 写 |
| Segments | `meeting_segments` | `store/meeting_segment_store.go` | `CreateMeetingSegment/AppendMeetingSegments/GetMeetingSegment/ListMeetingSegments/UpdateMeetingSegment/DeleteMeetingSegment`；`(meeting_id,source,seq)` 唯一；append 按 key upsert（批内后写覆盖、重试幂等）并按输入顺序返回；首次使用 speaker label 自动建 speaker；speaker_id/label 互斥且必须归属同 meeting；时间轴 `0 <= start_ms <= end_ms <= 24h`、seq>=0、text<=10000、批<=500；列表按 start_ms/seq 排序并支持 source/speaker 过滤与分页（默认 200，上限 1000） |
| Minutes | `meeting_minutes` | `store/meeting_minutes_store.go` | `GetMeetingMinutes/ListMeetingMinutes/SaveMeetingMinutes/UpdateMeetingMinutes/DeleteMeetingMinutes`；`meeting_id` 唯一；Save upsert patch 省略字段保留/显式 null 清空/list wrapper 替换整表，summarizing 时推进 ready；Update 以 `expected_updated_at` 乐观并发（陈旧 Aborted）；chapters/decisions/action_items 引用 segment 必须属于同 meeting；document_id 必须为 caller scope 可见未软删非 agentShare documents；列表 meeting/document 过滤分页（默认 20，上限 100）；删除行保留 meeting |

细粒度映射、差异、错误码与测试矩阵见
[`store/README.md`](./store/README.md) §12、[`api/README.md`](./api/README.md) §13 与
[`README.md`](./README.md) MeetingService 交付章节。

## 真实 PG 测试与验证范围

真实 PG 测试（复用临时库 harness `lobe_native_conversation_store_*` / `..._api_*`，测试结束
`DROP DATABASE ... WITH (FORCE)` 并检查残留，不触碰 `lobechat_test_hl`，`-p 1`）：

- store：`meeting_store_test.go`、`meeting_speakers_segments_minutes_store_test.go`
- api：`meeting_handler_auth_test.go`（33 RPC 未认证/匿名/ nil DB）、`meeting_handler_pg_test.go`、
  `meeting_entities_handler_pg_test.go`
- 单元：`core/meeting_test.go`、`app/meeting_service_test.go`

覆盖：四实体 CRUD/列表分页过滤；meeting 生命周期与状态机、audio 附件校验、refine 重跑替换、
minutes Save/Complete/Fail；speaker/segment 归属与时间轴、append 幂等与批内覆盖、FK SET NULL；
minutes 字段校验、局部 patch、清空、文档/引用越域、乐观并发版本冲突；跨用户/跨 workspace/
跨 meeting 越权；viewer/non-member 权限；唯一/缺失/状态/引用冲突；meeting 删除级联。

## 命令原始输出

### 01 `go test -p 1 -count=1 ./internal/domain/conversation/...`

```text
$ go test -p 1 -count=1 ./internal/domain/conversation/...
?   	github.com/hardy-one/lobehub-native/internal/domain/conversation	[no test files]
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/api	42.866s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/app	0.008s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/core	0.004s
ok  	github.com/hardy-one/lobehub-native/internal/domain/conversation/store	41.388s
exit=0
```

### 02 `go vet` + `golangci-lint run`

```text
$ go vet ./internal/domain/conversation/...
exit=0
$ golangci-lint run ./internal/domain/conversation/...
0 issues.
exit=0
```

### 03 `go build ./...` + `CGO_ENABLED=0 go build ./...`

```text
$ go build ./...
exit=0
$ CGO_ENABLED=0 go build ./...
exit=0
```

### 04 `make gen-check` + proto `buf lint` / `buf breaking`

```text
$ make gen-check
cd proto && buf generate
sqlc generate
exit=0
$ cd proto && buf lint && buf breaking --against buf.baseline.bin
exit=0
```

### 05 临时库残留检查

```text
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname like 'lobe_native_conversation_%' order by 1"
exit=0
$ docker exec lobe-postgres psql -U postgres -d postgres -Atc "select datname from pg_database where datname = 'lobechat_test_hl'"
lobechat_test_hl
exit=0
```

（第一条无输出表示无 `lobe_native_conversation_*` 临时库残留；`lobechat_test_hl` 保留未动。）

## 差异与缺口

- 范围外未实现：真实音视频采集/转写/AI 纪要生成、外部会议平台集成、实时推送、日历邀请、
  文件对象存储、edge/`cmd/lobe-core` 装配与统一跨域 TrashService。
- 与基线差异：原生 API 为 speakers/segments/minutes 列表增加显式 limit/offset/上限与
  total；minutes 增加 `expected_updated_at` 乐观并发版本检查（陈旧 Aborted）；minutes
  chapters/decisions/action_items 引用 segment 归属同 meeting 与 document 可见性校验为原生
  加固（基线仅存 JSON / 依赖 router 的 document 查询）；workspace 模式写入要求活跃
  `workspace_members` 且 role>=member，读写 scope 叠加成员围栏。
- 未实现基线 meeting detail 的 audio URL/文件元数据拼装与 restricted knowledge base 守卫
  （仅做 files 可见性/未软删与音频类型校验）；基线 `renameSpeaker` 仅改 display_name，原生
  另支持修改唯一 label，并提供单 speaker Get/Delete 与分页列表。
- schema 无 minutes 版本列，版本语义以 `updated_at` 微秒精度承载；chapters/decisions/
  action_items 为 JSONB，不建立数据库级 segment 外键；删除 speaker 依赖 FK SET NULL。
