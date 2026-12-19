package api_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	identityv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/identity"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/app"
	"github.com/hardy-one/lobehub-native/internal/domain/identity/store"
	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	authnstore "github.com/hardy-one/lobehub-native/internal/edge/authn/store"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestAPIKeyPGPersonalLifecycleAndIsolation(t *testing.T) {
	secret := setApiKeyTestSecret(t)
	resetDatabase(t)
	insertUserProfile(t, "user_owner", "", "owner@example.com", "Owner Name", "owner")
	insertUser(t, "user_other")

	clock := newMutableClock(time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC))
	svc := app.NewAPIKeyService(testDB, app.WithAPIKeyClock(clock.Now))
	owner := startApiKeyServer(t, svc, testActor(t, "user_owner", ""))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	created, err := owner.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Full access"}))
	if err != nil {
		t.Fatalf("CreateApiKey full: %v", err)
	}
	if len(created.Msg.GetKey()) != 64 || !strings.HasPrefix(created.Msg.GetKey(), store.APIKeyPrefix) {
		t.Fatalf("plaintext key shape invalid: %q", created.Msg.GetKey())
	}
	fullKey := created.Msg.GetKey()
	fullRec := created.Msg.GetApiKey()
	if fullRec == nil || fullRec.GetId() == "" || fullRec.GetName() != "Full access" ||
		fullRec.GetUserId() != "user_owner" || fullRec.WorkspaceId != nil ||
		!fullRec.GetEnabled() || !fullRec.GetFullAccess() || len(fullRec.GetScopes()) != 0 ||
		!fullRec.GetIsMine() || fullRec.GetExpiresAt() != nil || fullRec.Creator != nil {
		t.Fatalf("created full record = %+v", fullRec)
	}
	if !fullRec.GetCreatedAt().AsTime().Equal(clock.Now()) || !fullRec.GetUpdatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("created timestamps = %v/%v", fullRec.GetCreatedAt().AsTime(), fullRec.GetUpdatedAt().AsTime())
	}
	var storedKey, storedHash string
	if err := testDB.QueryRowContext(ctx, `SELECT key, key_hash FROM api_keys WHERE id = $1`, fullRec.GetId()).Scan(&storedKey, &storedHash); err != nil {
		t.Fatalf("query stored key: %v", err)
	}
	if storedKey == fullKey || strings.Contains(storedKey, fullKey) || !strings.Contains(storedKey, ":") {
		t.Fatal("stored key is not encrypted KeyVaults ciphertext")
	}
	if storedHash != store.HashAPIKeyWithSecret(fullKey, secret) {
		t.Fatal("stored key_hash mismatch")
	}

	clock.Advance(time.Minute)
	expires := clock.Now().Add(24 * time.Hour)
	restricted, err := owner.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name:      "Restricted",
		ExpiresAt: timestamppb.New(expires),
		Scopes:    []string{"file:read", "chat:write"},
	}))
	if err != nil {
		t.Fatalf("CreateApiKey restricted: %v", err)
	}
	restrictedKey := restricted.Msg.GetKey()
	restrictedRec := restricted.Msg.GetApiKey()
	if restrictedRec.GetFullAccess() || len(restrictedRec.GetScopes()) != 2 ||
		restrictedRec.GetScopes()[0] != "file:read" || restrictedRec.GetScopes()[1] != "chat:write" {
		t.Fatalf("restricted record = %+v", restrictedRec)
	}
	if restrictedRec.GetExpiresAt() == nil || !restrictedRec.GetExpiresAt().AsTime().Equal(expires) {
		t.Fatalf("expires_at = %v, want %v", restrictedRec.GetExpiresAt(), expires)
	}

	clock.Advance(time.Minute)
	normalized, err := owner.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name:   "Explicit full",
		Scopes: []string{"*", "chat:read", "device:operate"},
	}))
	if err != nil {
		t.Fatalf("CreateApiKey normalized: %v", err)
	}
	normRec := normalized.Msg.GetApiKey()
	if !normRec.GetFullAccess() || len(normRec.GetScopes()) != 2 || normRec.GetScopes()[0] != "*" ||
		normRec.GetScopes()[1] != "device:operate" {
		t.Fatalf("normalized scopes = %v", normRec.GetScopes())
	}

	if _, err := owner.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name: "Bad scope", Scopes: []string{"billing:read"},
	})); err == nil {
		t.Fatal("expected unknown scope rejection")
	} else {
		requireCode(t, err, connect.CodeInvalidArgument)
	}

	// List ordering, creator profile, metadata-only payload.
	listed, err := owner.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil {
		t.Fatalf("GetApiKeys: %v", err)
	}
	items := listed.Msg.GetItems()
	if len(items) != 3 || items[0].GetName() != "Explicit full" ||
		items[1].GetName() != "Restricted" || items[2].GetName() != "Full access" {
		t.Fatalf("list order = %+v", items)
	}
	for _, item := range items {
		if item.Creator == nil || *item.Creator != "Owner Name" || !item.GetIsMine() {
			t.Fatalf("list item creator/is_mine = %+v", item)
		}
	}
	listJSON, err := protojson.Marshal(listed.Msg)
	if err != nil {
		t.Fatalf("protojson list: %v", err)
	}
	for _, leaked := range []string{fullKey, restrictedKey, storedKey, storedHash, "keyHash", "key_hash"} {
		if strings.Contains(string(listJSON), leaked) {
			t.Fatalf("GetApiKeys leaked sensitive value %q", leaked)
		}
	}

	// Get by key / id.
	byKey, err := owner.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: fullKey}))
	if err != nil || byKey.Msg.GetApiKey().GetId() != fullRec.GetId() {
		t.Fatalf("GetApiKey = %+v, %v", byKey, err)
	}
	byKeyJSON, _ := protojson.Marshal(byKey.Msg)
	if strings.Contains(string(byKeyJSON), fullKey) || strings.Contains(string(byKeyJSON), storedHash) {
		t.Fatal("GetApiKey leaked plaintext key or hash")
	}
	byID, err := owner.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: fullRec.GetId()}))
	if err != nil || byID.Msg.GetApiKey().GetName() != "Full access" {
		t.Fatalf("GetApiKeyById = %+v, %v", byID, err)
	}
	for _, key := range []string{store.APIKeyPrefix + strings.Repeat("q", 58), "malformed"} {
		_, err := owner.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: key}))
		requireCode(t, err, connect.CodeNotFound)
	}
	_, err = owner.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: "missing"}))
	requireCode(t, err, connect.CodeNotFound)

	// Validate active / expired keys.
	validResp, err := owner.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: fullKey}))
	if err != nil || !validResp.Msg.GetValid() {
		t.Fatalf("ValidateApiKey full = %+v, %v", validResp, err)
	}
	validRestricted, err := owner.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: restrictedKey}))
	if err != nil || !validRestricted.Msg.GetValid() {
		t.Fatalf("ValidateApiKey restricted = %+v, %v", validRestricted, err)
	}
	if invalid, err := owner.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: "malformed"})); err != nil || invalid.Msg.GetValid() {
		t.Fatalf("ValidateApiKey malformed = %+v, %v", invalid, err)
	}
	expiredCreate, err := owner.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name:      "Expired",
		ExpiresAt: timestamppb.New(clock.Now().Add(-time.Hour)),
	}))
	if err != nil {
		t.Fatalf("CreateApiKey expired: %v", err)
	}
	expiredKey := expiredCreate.Msg.GetKey()
	expiredRec := expiredCreate.Msg.GetApiKey()
	if expiredRec.GetExpiresAt() == nil {
		t.Fatal("expired key expires_at not persisted")
	}
	if valid, err := owner.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: expiredKey})); err != nil || valid.Msg.GetValid() {
		t.Fatalf("ValidateApiKey expired = %+v, %v", valid, err)
	}

	// Update: rename, disable, clear expiry, replace scopes; updated_at bumps.
	clock.Advance(time.Hour)
	newName := "Renamed"
	disabled := false
	updateResp, err := owner.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id: restrictedRec.GetId(),
		Value: &identityv1.UpdateApiKeyValue{
			Name:      &newName,
			Enabled:   &disabled,
			ExpiresAt: &identityv1.ApiKeyTimestampPatch{},
			Scopes:    &identityv1.ApiKeyScopesPatch{Values: []string{"device:operate"}},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateApiKey: %v", err)
	}
	updated := updateResp.Msg.GetApiKey()
	if updated.GetName() != "Renamed" || updated.GetEnabled() || updated.GetExpiresAt() != nil ||
		len(updated.GetScopes()) != 1 || updated.GetScopes()[0] != "device:operate" || updated.GetFullAccess() {
		t.Fatalf("updated key = %+v", updated)
	}
	if !updated.GetUpdatedAt().AsTime().Equal(clock.Now()) {
		t.Fatalf("updated_at = %v, want %v", updated.GetUpdatedAt().AsTime(), clock.Now())
	}
	if valid, err := owner.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: restrictedKey})); err != nil || valid.Msg.GetValid() {
		t.Fatalf("ValidateApiKey disabled = %+v, %v", valid, err)
	}
	// Clear scopes to full access and re-enable + set expiry.
	clock.Advance(time.Hour)
	enabled := true
	newExpiry := clock.Now().Add(2 * time.Hour)
	clearResp, err := owner.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id: restrictedRec.GetId(),
		Value: &identityv1.UpdateApiKeyValue{
			Enabled:   &enabled,
			ExpiresAt: &identityv1.ApiKeyTimestampPatch{Value: timestamppb.New(newExpiry)},
			Scopes:    &identityv1.ApiKeyScopesPatch{},
		},
	}))
	if err != nil {
		t.Fatalf("UpdateApiKey clear: %v", err)
	}
	cleared := clearResp.Msg.GetApiKey()
	if !cleared.GetEnabled() || !cleared.GetFullAccess() || len(cleared.GetScopes()) != 0 ||
		cleared.GetExpiresAt() == nil || !cleared.GetExpiresAt().AsTime().Equal(newExpiry) {
		t.Fatalf("cleared key = %+v", cleared)
	}
	_, err = owner.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id: restrictedRec.GetId(), Value: &identityv1.UpdateApiKeyValue{},
	}))
	requireCode(t, err, connect.CodeInvalidArgument)
	_, err = owner.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id: "missing", Value: &identityv1.UpdateApiKeyValue{Name: &newName},
	}))
	requireCode(t, err, connect.CodeNotFound)

	// Cross-user isolation.
	other := startApiKeyServer(t, svc, testActor(t, "user_other", ""))
	otherList, err := other.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil || len(otherList.Msg.GetItems()) != 0 {
		t.Fatalf("other user list = %+v, %v", otherList, err)
	}
	_, err = other.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: fullKey}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = other.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: fullRec.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = other.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id: fullRec.GetId(), Value: &identityv1.UpdateApiKeyValue{Name: &newName},
	}))
	requireCode(t, err, connect.CodeNotFound)
	otherDelete, err := other.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: fullRec.GetId()}))
	if err != nil || otherDelete.Msg.GetDeleted() {
		t.Fatalf("other delete = %+v, %v", otherDelete, err)
	}
	otherValidate, err := other.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: fullKey}))
	if err != nil || otherValidate.Msg.GetValid() {
		t.Fatalf("other validate = %+v, %v", otherValidate, err)
	}
	otherCreated, err := other.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Other key"}))
	if err != nil {
		t.Fatalf("other create: %v", err)
	}
	otherKey := otherCreated.Msg.GetKey()

	// Delete one key, then DeleteAll only removes caller keys.
	delResp, err := owner.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: fullRec.GetId()}))
	if err != nil || !delResp.Msg.GetDeleted() {
		t.Fatalf("DeleteApiKey = %+v, %v", delResp, err)
	}
	delAgain, err := owner.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: fullRec.GetId()}))
	if err != nil || delAgain.Msg.GetDeleted() {
		t.Fatalf("second DeleteApiKey = %+v, %v", delAgain, err)
	}
	if valid, err := owner.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: fullKey})); err != nil || valid.Msg.GetValid() {
		t.Fatalf("deleted key validated = %+v, %v", valid, err)
	}
	// Remaining owner keys: Explicit full, Restricted(cleared), Expired = 3.
	deleteAll, err := owner.client.DeleteAllApiKeys(ctx, connect.NewRequest(&identityv1.DeleteAllApiKeysRequest{}))
	if err != nil {
		t.Fatalf("DeleteAllApiKeys: %v", err)
	}
	if len(deleteAll.Msg.GetItems()) != 3 {
		t.Fatalf("DeleteAll count = %d, want 3", len(deleteAll.Msg.GetItems()))
	}
	ownerAfter, err := owner.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil || len(ownerAfter.Msg.GetItems()) != 0 {
		t.Fatalf("owner keys after DeleteAll = %+v, %v", ownerAfter, err)
	}
	if valid, err := other.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: otherKey})); err != nil || !valid.Msg.GetValid() {
		t.Fatalf("other key affected by DeleteAll = %+v, %v", valid, err)
	}

	// Full-access API key actors can manage keys, but cannot grant explicit
	// scopes they do not hold themselves.
	fullActor := startApiKeyServer(t, svc, testAPIKeyActor(t, "user_owner", "", nil))
	_, err = fullActor.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name: "Escalation", Scopes: []string{"device:operate"},
	}))
	requireCode(t, err, connect.CodePermissionDenied)
	holderActor := startApiKeyServer(t, svc, testAPIKeyActor(t, "user_owner", "", []string{"*", "device:operate"}))
	holderCreate, err := holderActor.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name: "Allowed explicit", Scopes: []string{"device:operate"},
	}))
	if err != nil || len(holderCreate.Msg.GetApiKey().GetScopes()) != 1 {
		t.Fatalf("holder create = %+v, %v", holderCreate, err)
	}
	if !strings.HasPrefix(holderCreate.Msg.GetKey(), store.APIKeyPrefix) {
		t.Fatal("holder key plaintext missing")
	}
}

func TestAPIKeyPGWorkspaceAdminAndInboxKey(t *testing.T) {
	setApiKeyTestSecret(t)
	resetDatabase(t)
	for _, id := range []string{"owner_1", "admin_1", "member_1", "outsider"} {
		insertUser(t, id)
	}
	insertWorkspace(t, "ws_1", "owner_1")
	insertWorkspace(t, "ws_2", "outsider")
	insertWorkspaceMember(t, "ws_1", "owner_1", "owner", false)
	insertWorkspaceMember(t, "ws_1", "admin_1", "admin", false)
	insertWorkspaceMember(t, "ws_1", "member_1", "member", false)
	insertWorkspaceMember(t, "ws_2", "outsider", "owner", false)

	execSQL(t, `INSERT INTO agents (id, title, user_id, workspace_id, visibility) VALUES
		('agt_inbox_personal', 'Hosted Agent', 'owner_1', NULL, 'public'),
		('agt_normal_personal', 'Normal Agent', 'owner_1', NULL, 'public'),
		('agt_inbox_other', 'Other Hosted', 'member_1', NULL, 'public'),
		('agt_inbox_ws', 'WS Hosted', 'owner_1', 'ws_1', 'public')`)
	execSQL(t, `UPDATE agents SET agency_config = '{"heterogeneousProvider":{"type":"openclaw","delivery":"inbox"}}'::jsonb
		WHERE id IN ('agt_inbox_personal', 'agt_inbox_other', 'agt_inbox_ws')`)
	execSQL(t, `UPDATE agents SET agency_config = '{}'::jsonb WHERE id = 'agt_normal_personal'`)

	clock := newMutableClock(time.Date(2026, 12, 19, 14, 0, 0, 0, time.UTC))
	svc := app.NewAPIKeyService(testDB, app.WithAPIKeyClock(clock.Now))
	ownerWS := startApiKeyServer(t, svc, testActor(t, "owner_1", "ws_1"))
	ownerPersonal := startApiKeyServer(t, svc, testActor(t, "owner_1", ""))
	memberWS := startApiKeyServer(t, svc, testActor(t, "member_1", "ws_1"))
	adminWS := startApiKeyServer(t, svc, testActor(t, "admin_1", "ws_1"))
	outsiderWS := startApiKeyServer(t, svc, testActor(t, "outsider", "ws_2"))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	ownerKey, err := ownerWS.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Owner workspace"}))
	if err != nil {
		t.Fatalf("owner ws create: %v", err)
	}
	ownerKeyRec := ownerKey.Msg.GetApiKey()
	if ownerKeyRec.WorkspaceId == nil || *ownerKeyRec.WorkspaceId != "ws_1" {
		t.Fatalf("owner workspace_id = %v", ownerKeyRec.WorkspaceId)
	}
	memberKey, err := memberWS.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Member workspace"}))
	if err != nil {
		t.Fatalf("member ws create: %v", err)
	}
	memberKeyRec := memberKey.Msg.GetApiKey()
	personalKey, err := ownerPersonal.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Owner personal"}))
	if err != nil {
		t.Fatalf("owner personal create: %v", err)
	}
	outsideKey, err := outsiderWS.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Other ws"}))
	if err != nil {
		t.Fatalf("outsider ws create: %v", err)
	}

	// Non-admin member sees only own workspace key.
	memberList, err := memberWS.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil || len(memberList.Msg.GetItems()) != 1 || memberList.Msg.GetItems()[0].GetId() != memberKeyRec.GetId() {
		t.Fatalf("member list = %+v, %v", memberList, err)
	}
	_, err = memberWS.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: ownerKeyRec.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = memberWS.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: ownerKey.Msg.GetKey()}))
	requireCode(t, err, connect.CodeNotFound)
	name := "Hacked"
	_, err = memberWS.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id: ownerKeyRec.GetId(), Value: &identityv1.UpdateApiKeyValue{Name: &name},
	}))
	requireCode(t, err, connect.CodeNotFound)
	memberDelete, err := memberWS.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: ownerKeyRec.GetId()}))
	if err != nil || memberDelete.Msg.GetDeleted() {
		t.Fatalf("member delete owner key = %+v, %v", memberDelete, err)
	}

	// Admin sees all workspace keys but cannot edit another member's key.
	adminList, err := adminWS.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil || len(adminList.Msg.GetItems()) != 2 {
		t.Fatalf("admin list = %+v, %v", adminList, err)
	}
	for _, item := range adminList.Msg.GetItems() {
		if item.GetIsMine() {
			t.Fatalf("admin should not own workspace keys: %+v", item)
		}
	}
	permErr := requireCode(t, func() error {
		_, err := adminWS.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
			Id: memberKeyRec.GetId(), Value: &identityv1.UpdateApiKeyValue{Name: &name},
		}))
		return err
	}(), connect.CodePermissionDenied)
	if permErr.Message() != "Only the API Key creator can edit this key" {
		t.Fatalf("creator check message = %q", permErr.Message())
	}

	// Personal vs workspace and cross-workspace isolation.
	personalList, err := ownerPersonal.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil || len(personalList.Msg.GetItems()) != 1 || personalList.Msg.GetItems()[0].GetId() != personalKey.Msg.GetApiKey().GetId() {
		t.Fatalf("personal list = %+v, %v", personalList, err)
	}
	_, err = ownerPersonal.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: ownerKeyRec.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = ownerWS.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: personalKey.Msg.GetApiKey().GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsiderWS.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: ownerKeyRec.GetId()}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsiderWS.client.GetApiKey(ctx, connect.NewRequest(&identityv1.GetApiKeyRequest{Key: ownerKey.Msg.GetKey()}))
	requireCode(t, err, connect.CodeNotFound)
	if valid, err := outsiderWS.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: ownerKey.Msg.GetKey()})); err != nil || valid.Msg.GetValid() {
		t.Fatalf("outsider validate across workspace = %+v, %v", valid, err)
	}
	if valid, err := outsiderWS.client.ValidateApiKey(ctx, connect.NewRequest(&identityv1.ValidateApiKeyRequest{Key: outsideKey.Msg.GetKey()})); err != nil || !valid.Msg.GetValid() {
		t.Fatalf("outsider own validate = %+v, %v", valid, err)
	}

	// Admin DeleteAll removes only admin's own keys, never others.
	if _, err := adminWS.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Admin own"})); err != nil {
		t.Fatalf("admin create: %v", err)
	}
	adminDeleteAll, err := adminWS.client.DeleteAllApiKeys(ctx, connect.NewRequest(&identityv1.DeleteAllApiKeysRequest{}))
	if err != nil || len(adminDeleteAll.Msg.GetItems()) != 1 {
		t.Fatalf("admin DeleteAll = %+v, %v", adminDeleteAll, err)
	}
	if found, err := ownerWS.client.GetApiKeyById(ctx, connect.NewRequest(&identityv1.GetApiKeyByIdRequest{Id: ownerKeyRec.GetId()})); err != nil || found.Msg.GetApiKey().GetId() != ownerKeyRec.GetId() {
		t.Fatalf("owner key lost after admin DeleteAll: %+v, %v", found, err)
	}

	// Agent inbox keys.
	inboxPersonal, err := ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{
		AgentId: "agt_inbox_personal",
	}))
	if err != nil {
		t.Fatalf("CreateAgentInboxKey personal: %v", err)
	}
	if inboxPersonal.Msg.GetName() != "Hosted Agent inbox" || len(inboxPersonal.Msg.GetKey()) != 64 {
		t.Fatalf("inbox key response = %+v", inboxPersonal.Msg)
	}
	wantExpiry := clock.Now().Add(30 * 24 * time.Hour)
	if inboxPersonal.Msg.GetExpiresAt() == nil || !inboxPersonal.Msg.GetExpiresAt().AsTime().Equal(wantExpiry) {
		t.Fatalf("inbox expiry = %v, want %v", inboxPersonal.Msg.GetExpiresAt(), wantExpiry)
	}
	inboxList, err := ownerPersonal.client.GetApiKeys(ctx, connect.NewRequest(&identityv1.GetApiKeysRequest{}))
	if err != nil {
		t.Fatalf("list after inbox key: %v", err)
	}
	var inboxItem *identityv1.ApiKey
	for _, item := range inboxList.Msg.GetItems() {
		if item.GetId() == inboxPersonal.Msg.GetId() {
			inboxItem = item
		}
	}
	if inboxItem == nil || inboxItem.GetFullAccess() || len(inboxItem.GetScopes()) != 1 ||
		inboxItem.GetScopes()[0] != "agent-inbox:agt_inbox_personal" {
		t.Fatalf("inbox key listed = %+v", inboxItem)
	}
	// expires_in_days clamps to 1..365.
	clampedLow, err := ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{
		AgentId: "agt_inbox_personal", ExpiresInDays: i32ptr(0),
	}))
	if err != nil {
		t.Fatalf("inbox clamp low: %v", err)
	}
	if clampedLow.Msg.GetExpiresAt() == nil || !clampedLow.Msg.GetExpiresAt().AsTime().Equal(clock.Now().Add(24*time.Hour)) {
		t.Fatalf("clamped low expiry = %v", clampedLow.Msg.GetExpiresAt())
	}
	clampedHigh, err := ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{
		AgentId: "agt_inbox_personal", ExpiresInDays: i32ptr(999),
	}))
	if err != nil {
		t.Fatalf("inbox clamp high: %v", err)
	}
	if clampedHigh.Msg.GetExpiresAt() == nil || !clampedHigh.Msg.GetExpiresAt().AsTime().Equal(clock.Now().Add(365*24*time.Hour)) {
		t.Fatalf("clamped high expiry = %v", clampedHigh.Msg.GetExpiresAt())
	}
	_, err = ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_normal_personal"}))
	preconditionErr := requireCode(t, err, connect.CodeFailedPrecondition)
	if preconditionErr.Message() != "Only a hosted External Agent has an inbox" {
		t.Fatalf("non-inbox message = %q", preconditionErr.Message())
	}
	_, err = ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_inbox_other"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "missing"}))
	requireCode(t, err, connect.CodeNotFound)
	// Workspace-scoped inbox agent: only matching workspace actor reaches it.
	wsInbox, err := ownerWS.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_inbox_ws"}))
	if err != nil || wsInbox.Msg.GetName() != "WS Hosted inbox" {
		t.Fatalf("workspace inbox key = %+v, %v", wsInbox, err)
	}
	_, err = ownerPersonal.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_inbox_ws"}))
	requireCode(t, err, connect.CodeNotFound)
	_, err = outsiderWS.client.CreateAgentInboxKey(ctx, connect.NewRequest(&identityv1.CreateAgentInboxKeyRequest{AgentId: "agt_inbox_ws"}))
	requireCode(t, err, connect.CodeNotFound)
}

func TestAPIKeyPGEdgeVerifierIntegration(t *testing.T) {
	setApiKeyTestSecret(t)
	resetDatabase(t)
	insertUser(t, "user_owner")
	insertUser(t, "user_member")
	insertWorkspace(t, "ws_1", "user_owner")
	insertWorkspaceMember(t, "ws_1", "user_owner", "owner", false)
	insertWorkspaceMember(t, "ws_1", "user_member", "member", false)

	clock := newMutableClock(time.Date(2026, 12, 19, 16, 0, 0, 0, time.UTC))
	svc := app.NewAPIKeyService(testDB, app.WithAPIKeyClock(clock.Now))
	ownerPersonal := startApiKeyServer(t, svc, testActor(t, "user_owner", ""))
	ownerWS := startApiKeyServer(t, svc, testActor(t, "user_owner", "ws_1"))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	fullKeyResp, err := ownerPersonal.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Verifier full"}))
	if err != nil {
		t.Fatalf("create full key: %v", err)
	}
	fullKey := fullKeyResp.Msg.GetKey()
	fullID := fullKeyResp.Msg.GetApiKey().GetId()

	restrictedResp, err := ownerPersonal.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name: "Verifier restricted", Scopes: []string{"file:read"},
	}))
	if err != nil {
		t.Fatalf("create restricted key: %v", err)
	}
	restrictedKey := restrictedResp.Msg.GetKey()

	disabledResp, err := ownerPersonal.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Verifier disabled"}))
	if err != nil {
		t.Fatalf("create disabled key: %v", err)
	}
	disabledKey := disabledResp.Msg.GetKey()
	disabled := false
	if _, err := ownerPersonal.client.UpdateApiKey(ctx, connect.NewRequest(&identityv1.UpdateApiKeyRequest{
		Id:    disabledResp.Msg.GetApiKey().GetId(),
		Value: &identityv1.UpdateApiKeyValue{Enabled: &disabled},
	})); err != nil {
		t.Fatalf("disable key: %v", err)
	}

	expiredResp, err := ownerPersonal.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{
		Name: "Verifier expired", ExpiresAt: timestamppb.New(clock.Now().Add(-time.Minute)),
	}))
	if err != nil {
		t.Fatalf("create expired key: %v", err)
	}
	expiredKey := expiredResp.Msg.GetKey()

	revokedResp, err := ownerPersonal.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Verifier revoked"}))
	if err != nil {
		t.Fatalf("create revoked key: %v", err)
	}
	revokedKey := revokedResp.Msg.GetKey()
	if _, err := ownerPersonal.client.DeleteApiKey(ctx, connect.NewRequest(&identityv1.DeleteApiKeyRequest{Id: revokedResp.Msg.GetApiKey().GetId()})); err != nil {
		t.Fatalf("revoke key: %v", err)
	}

	wsKeyResp, err := ownerWS.client.CreateApiKey(ctx, connect.NewRequest(&identityv1.CreateApiKeyRequest{Name: "Verifier workspace"}))
	if err != nil {
		t.Fatalf("create workspace key: %v", err)
	}
	wsKey := wsKeyResp.Msg.GetKey()

	edgeStore, err := authnstore.NewAPIKeyStore(testDB)
	if err != nil {
		t.Fatalf("authn store: %v", err)
	}
	workspaceAccess, err := authnstore.NewWorkspaceAccess(testDB)
	if err != nil {
		t.Fatalf("workspace access: %v", err)
	}
	lastUsed := newRecordingLastUsed()
	verifier := &authn.APIKeyVerifier{
		Store:     edgeStore,
		LastUsed:  lastUsed,
		Workspace: workspaceAccess,
		Clock:     clock.Now,
	}
	verify := func(transport authn.Transport, key string, extraHeaders map[string]string) (*authn.APIKeyResult, error) {
		headers := http.Header{}
		if transport == authn.TransportOpenAPI {
			headers.Set(authn.HeaderAuthorization, "Bearer "+key)
		} else if key != "" {
			headers.Set(authn.HeaderAPIKey, key)
		}
		for name, value := range extraHeaders {
			headers.Set(name, value)
		}
		path := "/trpc/apiKey.getApiKeys"
		if transport == authn.TransportOpenAPI {
			path = "/api/v1/topics"
		}
		return verifier.Verify(ctx, transport, authn.NewRequest("POST", path, headers, nil), authn.EdgeInfo{})
	}

	// Personal full access key: verifies, records last_used, allows normal
	// scopes but not explicit device:operate.
	result, err := verify(authn.TransportTRPC, fullKey, nil)
	if err != nil {
		t.Fatalf("verify full key: %v", err)
	}
	if result.APIKeyID != fullID || result.UserID != "user_owner" || result.WorkspaceID != "" ||
		result.Actor.PrincipalType() != kernel.PrincipalAPIKey || result.Actor.UserID() != "user_owner" {
		t.Fatalf("full verify result = %+v", result)
	}
	if err := authn.RequireAPIKeyScope(result.Scopes, "file:write"); err != nil {
		t.Fatalf("full key normal scope rejected: %v", err)
	}
	if err := authn.RequireAPIKeyScope(result.Scopes, "device:operate"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("full key explicit scope should be forbidden, got %v", err)
	}
	select {
	case id := <-lastUsed.ch:
		if id != fullID {
			t.Fatalf("last_used id = %q, want %q", id, fullID)
		}
	case <-time.After(time.Second):
		t.Fatal("expected last_used update for verified key")
	}

	// Restricted key: scope allow/deny and explicit scope rejection.
	restrictedResult, err := verify(authn.TransportTRPC, restrictedKey, nil)
	if err != nil {
		t.Fatalf("verify restricted key: %v", err)
	}
	if len(restrictedResult.Scopes) != 1 || restrictedResult.Scopes[0] != "file:read" {
		t.Fatalf("restricted scopes = %v", restrictedResult.Scopes)
	}
	if err := authn.RequireAPIKeyScope(restrictedResult.Scopes, "file:read"); err != nil {
		t.Fatalf("restricted allowed scope rejected: %v", err)
	}
	if err := authn.RequireAPIKeyScope(restrictedResult.Scopes, "file:write"); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("restricted missing scope error = %v", err)
	}
	if authn.HasAPIKeyScope(restrictedResult.Scopes, "device:operate") {
		t.Fatal("restricted key must not satisfy explicit scope")
	}

	// Disabled, expired, revoked, unknown and malformed keys.
	if _, err := verify(authn.TransportTRPC, disabledKey, nil); !errors.Is(err, authn.ErrInvalidCredential) {
		t.Fatalf("disabled key error = %v", err)
	}
	if _, err := verify(authn.TransportTRPC, expiredKey, nil); !errors.Is(err, authn.ErrExpired) {
		t.Fatalf("expired key error = %v", err)
	}
	if _, err := verify(authn.TransportTRPC, revokedKey, nil); !errors.Is(err, authn.ErrInvalidCredential) {
		t.Fatalf("revoked key error = %v", err)
	}
	if _, err := verify(authn.TransportTRPC, store.APIKeyPrefix+strings.Repeat("q", 58), nil); !errors.Is(err, authn.ErrInvalidCredential) {
		t.Fatalf("unknown key error = %v", err)
	}
	if _, err := verify(authn.TransportTRPC, "malformed", nil); !errors.Is(err, authn.ErrInvalidCredential) {
		t.Fatalf("malformed key error = %v", err)
	}
	if _, err := verify(authn.TransportTRPC, "", nil); !errors.Is(err, authn.ErrUnauthenticated) {
		t.Fatalf("missing header error = %v", err)
	}

	// Workspace key: header binding and active membership.
	wsResult, err := verify(authn.TransportTRPC, wsKey, map[string]string{authn.HeaderWorkspaceID: "ws_1"})
	if err != nil || wsResult.WorkspaceID != "ws_1" || wsResult.Actor.WorkspaceID() != "ws_1" {
		t.Fatalf("workspace verify = %+v, %v", wsResult, err)
	}
	if _, err := verify(authn.TransportTRPC, wsKey, map[string]string{authn.HeaderWorkspaceID: "ws_other"}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("workspace mismatch error = %v", err)
	}
	if _, err := verify(authn.TransportTRPC, wsKey, nil); err != nil {
		t.Fatalf("workspace key without header should bind key workspace: %v", err)
	}
	execSQL(t, `UPDATE workspace_members SET deleted_at = now() WHERE workspace_id = 'ws_1' AND user_id = 'user_owner'`)
	if _, err := verify(authn.TransportTRPC, wsKey, map[string]string{authn.HeaderWorkspaceID: "ws_1"}); !errors.Is(err, authn.ErrForbidden) {
		t.Fatalf("removed workspace member error = %v", err)
	}
	execSQL(t, `UPDATE workspace_members SET deleted_at = NULL WHERE workspace_id = 'ws_1' AND user_id = 'user_owner'`)

	// OpenAPI bearer surface also accepts API keys.
	openResult, err := verify(authn.TransportOpenAPI, restrictedKey, nil)
	if err != nil || openResult.APIKeyID != restrictedResp.Msg.GetApiKey().GetId() {
		t.Fatalf("openapi verify = %+v, %v", openResult, err)
	}
	if _, err := verify(authn.TransportRouteHandler, fullKey, nil); !errors.Is(err, authn.ErrUnsupportedSurface) {
		t.Fatalf("route handler API key error = %v", err)
	}
}
