package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/core"
	"github.com/hardy-one/lobehub-native/internal/domain/integration/store"
)

// DeviceScope selects the personal or workspace device dimension for API
// calls. DeviceScopeAuto uses workspace mode when the actor is workspace-scoped
// and personal mode otherwise.
type DeviceScope int

const (
	DeviceScopeAuto DeviceScope = iota
	DeviceScopePersonal
	DeviceScopeWorkspace
)

// DeviceServiceOption customizes a DeviceService.
type DeviceServiceOption func(*DeviceService)

// WithDeviceClock overrides the clock used for timestamps and expiry checks.
func WithDeviceClock(now func() time.Time) DeviceServiceOption {
	return func(s *DeviceService) {
		if now != nil {
			s.now = now
		}
	}
}

// DeviceService implements Device and DeviceExecGrant application rules over
// the PostgreSQL stores. It is stateless and safe for concurrent use.
type DeviceService struct {
	db      *sql.DB
	members *store.MembershipStore
	now     func() time.Time
}

// NewDeviceService creates the device application service.
func NewDeviceService(db *sql.DB, opts ...DeviceServiceOption) *DeviceService {
	s := &DeviceService{
		db:      db,
		members: store.NewMembershipStore(db),
		now:     time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// DeviceExecutionAccess is the result of CheckDeviceExecAccess.
type DeviceExecutionAccess struct {
	Allowed   bool
	IsManager bool
	GrantID   string
	ExpiresAt *time.Time
}

func validationError(err error) error {
	if err == nil {
		return nil
	}
	var verr *core.ValidationError
	if errors.As(err, &verr) {
		return badRequest(verr.Error())
	}
	return badRequest(err.Error())
}

func validateDeviceRegistration(input store.RegisterDeviceInput) error {
	if err := core.ValidateDeviceID(input.DeviceID); err != nil {
		return validationError(err)
	}
	if err := core.ValidateClientIdentitySource(input.IdentitySource); err != nil {
		return validationError(err)
	}
	if err := core.ValidateOptionalDeviceColumn("hostname", input.Hostname, core.MaxDeviceHostnameLength); err != nil {
		return validationError(err)
	}
	if err := core.ValidateOptionalDeviceColumn("platform", input.Platform, core.MaxDeviceColumnLength); err != nil {
		return validationError(err)
	}
	if err := core.ValidateOptionalDeviceColumn("architecture", input.Architecture, core.MaxDeviceColumnLength); err != nil {
		return validationError(err)
	}
	if err := core.ValidateDeviceMetadata(input.Metadata); err != nil {
		return validationError(err)
	}
	return nil
}

func workspaceIDPtr(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (s *DeviceService) deviceStore(actor Actor) *store.DeviceStore {
	return store.NewDeviceStore(s.db, store.DeviceStoreOptions{
		UserID:      actor.UserID,
		WorkspaceID: workspaceIDPtr(actor.WorkspaceID),
		Clock:       s.now,
	})
}

func (s *DeviceService) grantStore(workspaceID string) *store.DeviceExecGrantStore {
	return store.NewDeviceExecGrantStore(s.db, store.DeviceExecGrantStoreOptions{
		WorkspaceID: workspaceID,
		Clock:       s.now,
	})
}

// RegisterDevice creates or refreshes one personal device row.
func (s *DeviceService) RegisterDevice(
	ctx context.Context,
	actor Actor,
	input store.RegisterDeviceInput,
) (*store.DeviceRecord, error) {
	normalized, err := personalActor(actor)
	if err != nil {
		return nil, err
	}
	if err := validateDeviceRegistration(input); err != nil {
		return nil, err
	}
	rec, err := s.deviceStore(normalized).RegisterPersonal(ctx, input)
	if err != nil {
		return nil, mapStoreError("register device", err)
	}
	return rec, nil
}

// RegisterWorkspaceDevice enrolls or refreshes one workspace device row.
func (s *DeviceService) RegisterWorkspaceDevice(
	ctx context.Context,
	actor Actor,
	input store.RegisterDeviceInput,
) (*store.DeviceRecord, error) {
	normalized, _, err := workspaceScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	if err := validateDeviceRegistration(input); err != nil {
		return nil, err
	}
	if input.Visibility != nil {
		if err := core.ValidateDeviceVisibility(*input.Visibility); err != nil {
			return nil, validationError(err)
		}
	}
	rec, err := s.deviceStore(normalized).RegisterWorkspace(ctx, input)
	if err != nil {
		return nil, mapStoreError("register workspace device", err)
	}
	return rec, nil
}

func (s *DeviceService) resolveListMode(
	ctx context.Context,
	actor Actor,
	scope DeviceScope,
) (Actor, bool, string, error) {
	switch scope {
	case DeviceScopeAuto:
		if normalized, err := actor.normalized(); err != nil {
			return Actor{}, false, "", err
		} else if normalized.WorkspaceID == "" {
			return normalized, false, "", nil
		}
		normalized, role, err := workspaceScope(ctx, s.members, actor, false)
		return normalized, true, role, err
	case DeviceScopePersonal:
		normalized, err := personalActor(actor)
		return normalized, false, "", err
	case DeviceScopeWorkspace:
		normalized, role, err := workspaceScope(ctx, s.members, actor, false)
		return normalized, true, role, err
	default:
		return Actor{}, false, "", badRequest("invalid device scope")
	}
}

// ListDevices returns personal or workspace-visible devices.
func (s *DeviceService) ListDevices(
	ctx context.Context,
	actor Actor,
	scope DeviceScope,
) ([]*store.DeviceRecord, error) {
	normalized, workspaceMode, _, err := s.resolveListMode(ctx, actor, scope)
	if err != nil {
		return nil, err
	}
	deviceStore := s.deviceStore(normalized)
	if workspaceMode {
		items, err := deviceStore.ListWorkspace(ctx)
		if err != nil {
			return nil, mapStoreError("list workspace devices", err)
		}
		return items, nil
	}
	items, err := deviceStore.ListPersonal(ctx)
	if err != nil {
		return nil, mapStoreError("list personal devices", err)
	}
	return items, nil
}

// GetDevice returns one device in the selected scope.
func (s *DeviceService) GetDevice(
	ctx context.Context,
	actor Actor,
	deviceID string,
	scope DeviceScope,
) (*store.DeviceRecord, error) {
	if err := core.ValidateDeviceID(deviceID); err != nil {
		return nil, validationError(err)
	}
	normalized, workspaceMode, _, err := s.resolveListMode(ctx, actor, scope)
	if err != nil {
		return nil, err
	}
	deviceStore := s.deviceStore(normalized)
	var rec *store.DeviceRecord
	if workspaceMode {
		rec, err = deviceStore.GetWorkspace(ctx, deviceID)
	} else {
		rec, err = deviceStore.GetPersonal(ctx, deviceID)
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("device not found")
	}
	if err != nil {
		return nil, mapStoreError("get device", err)
	}
	return rec, nil
}

func validateDeviceUpdate(update store.DeviceUpdate) error {
	if !update.FriendlyName.Set && !update.DefaultCWD.Set && !update.WorkingDirs.Set {
		return badRequest("at least one updatable field is required")
	}
	if update.WorkingDirs.Set {
		if err := core.ValidateWorkingDirs(update.WorkingDirs.Value); err != nil {
			return validationError(err)
		}
	}
	return nil
}

func (s *DeviceService) resolveWriteMode(
	ctx context.Context,
	actor Actor,
	scope DeviceScope,
) (Actor, bool, string, error) {
	switch scope {
	case DeviceScopeAuto:
		normalized, err := actor.normalized()
		if err != nil {
			return Actor{}, false, "", err
		}
		if normalized.WorkspaceID == "" {
			return normalized, false, "", nil
		}
		normalized, role, err := workspaceScope(ctx, s.members, actor, true)
		return normalized, true, role, err
	case DeviceScopePersonal:
		normalized, err := personalActor(actor)
		return normalized, false, "", err
	case DeviceScopeWorkspace:
		normalized, role, err := workspaceScope(ctx, s.members, actor, true)
		return normalized, true, role, err
	default:
		return Actor{}, false, "", badRequest("invalid device scope")
	}
}

// UpdateDevice patches user-owned fields on a personal or workspace device.
func (s *DeviceService) UpdateDevice(
	ctx context.Context,
	actor Actor,
	deviceID string,
	scope DeviceScope,
	update store.DeviceUpdate,
) (*store.DeviceRecord, error) {
	if err := core.ValidateDeviceID(deviceID); err != nil {
		return nil, validationError(err)
	}
	if err := validateDeviceUpdate(update); err != nil {
		return nil, err
	}
	normalized, workspaceMode, role, err := s.resolveWriteMode(ctx, actor, scope)
	if err != nil {
		return nil, err
	}
	deviceStore := s.deviceStore(normalized)
	if !workspaceMode {
		rec, err := deviceStore.UpdatePersonal(ctx, deviceID, update)
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("device not found")
		}
		if err != nil {
			return nil, mapStoreError("update device", err)
		}
		return rec, nil
	}
	current, err := deviceStore.GetWorkspace(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("workspace device not found")
	}
	if err != nil {
		return nil, mapStoreError("get workspace device", err)
	}
	if !core.CanEditWorkspaceDevice(role, normalized.UserID, current.UserID, current.Visibility) {
		return nil, forbidden("only the enrolling member, a workspace owner, or an admin (for public devices) can modify this device")
	}
	rec, err := deviceStore.UpdateWorkspace(ctx, deviceID, update)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("workspace device not found")
	}
	if err != nil {
		return nil, mapStoreError("update workspace device", err)
	}
	return rec, nil
}

// DeleteDevice hard-deletes one device in the selected scope.
func (s *DeviceService) DeleteDevice(
	ctx context.Context,
	actor Actor,
	deviceID string,
	scope DeviceScope,
) error {
	if err := core.ValidateDeviceID(deviceID); err != nil {
		return validationError(err)
	}
	normalized, workspaceMode, role, err := s.resolveWriteMode(ctx, actor, scope)
	if err != nil {
		return err
	}
	deviceStore := s.deviceStore(normalized)
	if !workspaceMode {
		if err := deviceStore.DeletePersonal(ctx, deviceID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return notFound("device not found")
			}
			return mapStoreError("delete device", err)
		}
		return nil
	}
	current, err := deviceStore.GetWorkspace(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return notFound("workspace device not found")
	}
	if err != nil {
		return mapStoreError("get workspace device", err)
	}
	if !core.CanEditWorkspaceDevice(role, normalized.UserID, current.UserID, current.Visibility) {
		return forbidden("only the enrolling member, a workspace owner, or an admin (for public devices) can remove this device")
	}
	if err := deviceStore.DeleteWorkspace(ctx, deviceID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFound("workspace device not found")
		}
		return mapStoreError("delete workspace device", err)
	}
	return nil
}

// SetWorkspaceDeviceVisibility publishes or privatizes one workspace device.
func (s *DeviceService) SetWorkspaceDeviceVisibility(
	ctx context.Context,
	actor Actor,
	deviceID, visibility string,
) (*store.DeviceRecord, error) {
	if err := core.ValidateDeviceID(deviceID); err != nil {
		return nil, validationError(err)
	}
	if err := core.ValidateDeviceVisibility(visibility); err != nil {
		return nil, validationError(err)
	}
	normalized, role, err := workspaceScope(ctx, s.members, actor, true)
	if err != nil {
		return nil, err
	}
	deviceStore := s.deviceStore(normalized)
	current, err := deviceStore.GetWorkspace(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("workspace device not found")
	}
	if err != nil {
		return nil, mapStoreError("get workspace device", err)
	}
	if !core.CanEditWorkspaceDevice(role, normalized.UserID, current.UserID, current.Visibility) {
		return nil, forbidden("only the enrolling member, a workspace owner, or an admin (for public devices) can change this device visibility")
	}
	if current.Visibility == visibility {
		return current, nil
	}
	rec, err := deviceStore.SetWorkspaceVisibility(ctx, deviceID, visibility)
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("workspace device not found")
	}
	if err != nil {
		return nil, mapStoreError("set workspace device visibility", err)
	}
	return rec, nil
}

// CheckDeviceExecAccess verifies whether the caller may run commands on a
// device. Personal devices are always allowed to their owner.
func (s *DeviceService) CheckDeviceExecAccess(
	ctx context.Context,
	actor Actor,
	deviceID string,
) (DeviceExecutionAccess, error) {
	if err := core.ValidateDeviceID(deviceID); err != nil {
		return DeviceExecutionAccess{}, validationError(err)
	}
	normalized, err := actor.normalized()
	if err != nil {
		return DeviceExecutionAccess{}, err
	}
	if normalized.WorkspaceID == "" {
		rec, err := s.deviceStore(normalized).GetPersonal(ctx, deviceID)
		if errors.Is(err, store.ErrNotFound) {
			return DeviceExecutionAccess{}, notFound("device not found")
		}
		if err != nil {
			return DeviceExecutionAccess{}, mapStoreError("get personal device", err)
		}
		_ = rec
		return DeviceExecutionAccess{Allowed: true, IsManager: true}, nil
	}
	normalized, role, err := workspaceScope(ctx, s.members, actor, false)
	if err != nil {
		return DeviceExecutionAccess{}, err
	}
	deviceStore := s.deviceStore(normalized)
	device, err := deviceStore.GetWorkspace(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return DeviceExecutionAccess{}, notFound("workspace device not found")
	}
	if err != nil {
		return DeviceExecutionAccess{}, mapStoreError("get workspace device", err)
	}
	if core.CanEditWorkspaceDevice(role, normalized.UserID, device.UserID, device.Visibility) {
		return DeviceExecutionAccess{Allowed: true, IsManager: true}, nil
	}
	if !core.CanOperateWorkspaceDevice(role, normalized.UserID, device.UserID, device.Visibility) {
		return DeviceExecutionAccess{Allowed: false}, nil
	}
	grant, err := s.grantStore(normalized.WorkspaceID).FindActive(ctx, deviceID, normalized.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return DeviceExecutionAccess{Allowed: false}, nil
	}
	if err != nil {
		return DeviceExecutionAccess{}, mapStoreError("find active device exec grant", err)
	}
	return DeviceExecutionAccess{
		Allowed:   true,
		GrantID:   grant.ID,
		ExpiresAt: grant.ExpiresAt,
	}, nil
}

func (s *DeviceService) editableWorkspaceDevice(
	ctx context.Context,
	actor Actor,
	deviceID string,
	requireWriter bool,
) (Actor, string, *store.DeviceRecord, error) {
	if err := core.ValidateDeviceID(deviceID); err != nil {
		return Actor{}, "", nil, validationError(err)
	}
	normalized, role, err := workspaceScope(ctx, s.members, actor, requireWriter)
	if err != nil {
		return Actor{}, "", nil, err
	}
	device, err := s.deviceStore(normalized).GetWorkspace(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return Actor{}, "", nil, notFound("workspace device not found")
	}
	if err != nil {
		return Actor{}, "", nil, mapStoreError("get workspace device", err)
	}
	if !core.CanEditWorkspaceDevice(role, normalized.UserID, device.UserID, device.Visibility) {
		return Actor{}, "", nil, forbidden("only the enrolling member, a workspace owner, or an admin (for public devices) can manage exec grants")
	}
	return normalized, role, device, nil
}

// GrantDeviceExec grants or replaces a member's exec grant on a workspace
// device.
func (s *DeviceService) GrantDeviceExec(
	ctx context.Context,
	actor Actor,
	input store.GrantDeviceExecInput,
) (*store.DeviceExecGrantRecord, error) {
	normalized, _, _, err := s.editableWorkspaceDevice(ctx, actor, input.DeviceID, true)
	if err != nil {
		return nil, err
	}
	granteeID := strings.TrimSpace(input.GranteeID)
	if granteeID == "" {
		return nil, badRequest("granteeId is required")
	}
	note := input.Note
	if note != nil {
		trimmed := strings.TrimSpace(*note)
		if trimmed == "" {
			note = nil
		} else {
			note = &trimmed
		}
	}
	if err := core.ValidateExecGrantNote(note); err != nil {
		return nil, validationError(err)
	}
	if input.ExpiresAt != nil && !input.ExpiresAt.After(s.now()) {
		return nil, badRequest("expiresAt must be in the future")
	}
	granteeRole, err := s.members.ActiveRole(ctx, normalized.WorkspaceID, granteeID)
	if errors.Is(err, store.ErrNotMember) {
		return nil, notFound("that user is not a workspace member")
	}
	if err != nil {
		return nil, mapStoreError("resolve grantee membership", err)
	}
	if !core.CanGrantExecTo(granteeRole) {
		return nil, badRequest("viewers cannot be granted exec")
	}
	rec, err := s.grantStore(normalized.WorkspaceID).Grant(ctx, store.GrantDeviceExecInput{
		DeviceID:  input.DeviceID,
		GranteeID: granteeID,
		GrantedBy: normalized.UserID,
		Note:      note,
		ExpiresAt: input.ExpiresAt,
	})
	if err != nil {
		return nil, mapStoreError("grant device exec", err)
	}
	return rec, nil
}

// RevokeDeviceExec revokes a member's active grant on a workspace device.
func (s *DeviceService) RevokeDeviceExec(
	ctx context.Context,
	actor Actor,
	deviceID, granteeID string,
) (bool, error) {
	normalized, _, _, err := s.editableWorkspaceDevice(ctx, actor, deviceID, true)
	if err != nil {
		return false, err
	}
	granteeID = strings.TrimSpace(granteeID)
	if granteeID == "" {
		return false, badRequest("granteeId is required")
	}
	revoked, err := s.grantStore(normalized.WorkspaceID).Revoke(ctx, deviceID, granteeID, normalized.UserID)
	if err != nil {
		return false, mapStoreError("revoke device exec", err)
	}
	return revoked, nil
}

// ListDeviceExecGrants lists active, unexpired grants on one editable
// workspace device.
func (s *DeviceService) ListDeviceExecGrants(
	ctx context.Context,
	actor Actor,
	deviceID string,
) ([]*store.DeviceExecGrantRecord, error) {
	normalized, _, _, err := s.editableWorkspaceDevice(ctx, actor, deviceID, true)
	if err != nil {
		return nil, err
	}
	items, err := s.grantStore(normalized.WorkspaceID).ListActive(ctx, deviceID)
	if err != nil {
		return nil, mapStoreError("list device exec grants", err)
	}
	return items, nil
}

// ListManagedDeviceExecGrants lists active grants on every workspace device the
// caller may edit.
func (s *DeviceService) ListManagedDeviceExecGrants(
	ctx context.Context,
	actor Actor,
) ([]*store.ManagedDeviceExecGrantRecord, error) {
	normalized, role, err := workspaceScope(ctx, s.members, actor, false)
	if err != nil {
		return nil, err
	}
	items, err := s.grantStore(normalized.WorkspaceID).ListActiveWithContext(ctx)
	if err != nil {
		return nil, mapStoreError("list managed device exec grants", err)
	}
	filtered := make([]*store.ManagedDeviceExecGrantRecord, 0, len(items))
	for _, item := range items {
		if core.CanEditWorkspaceDevice(role, normalized.UserID, item.EnrollerUserID, item.DeviceVisibility) {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}
