package store

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"time"
)

const (
	// ContactScopeRolePersonal is the personal space.
	ContactScopeRolePersonal = "personal"
	// ContactScopeRoleMember is an active member of the workspace.
	ContactScopeRoleMember = "member"
	// ContactScopeRoleExternal is a person paired with a member of the workspace.
	ContactScopeRoleExternal = "external"
)

// ContactUserProfileRecord mirrors ContactUserProfile.
type ContactUserProfileRecord struct {
	ID       string
	Username *string
	FullName *string
	Avatar   *string
}

// ContactAgentProfileRecord mirrors ContactAgentProfile.
type ContactAgentProfileRecord struct {
	AgentID         string
	Avatar          *string
	BackgroundColor *string
	Description     *string
	Name            *string
	Owner           *ContactUserProfileRecord
	ShareID         string
	Slug            *string
	Title           *string
}

// ContactWorkspaceRecord mirrors ContactWorkspace.
type ContactWorkspaceRecord struct {
	ID     string
	Name   string
	Avatar *string
}

// AddressBookItemRecord mirrors ContactItem.
type AddressBookItemRecord struct {
	Type        string
	User        *ContactUserProfileRecord
	Agent       *ContactAgentProfileRecord
	Available   bool
	External    bool
	OpenedToMe  bool
	CreatedAt   time.Time
	Remark      *string
	ContactID   string
	WorkspaceID *string
}

// ContactSearchResultRecord mirrors ContactSearchResult.
type ContactSearchResultRecord struct {
	Type     string
	Relation string
	User     *ContactUserProfileRecord
	Agent    *ContactAgentProfileRecord
}

// ContactProfileRecord mirrors the baseline userProfile aggregate.
type ContactProfileRecord struct {
	User         *ContactUserProfileRecord
	Relation     string
	SharedAgents []*ContactAgentProfileRecord
}

// ListPeopleResult is the baseline listPeople response.
type ListPeopleResult struct {
	People  []*ContactUserProfileRecord
	HasMore bool
}

const contactUserProfileColumns = `u.id, u.username, u.full_name, u.avatar`

const contactAgentProfileColumns = `ag.id, ag.avatar, ag.background_color,
	ag.description, ag.name, ag.slug, ag.title, ow.id, ow.username, ow.full_name,
	ow.avatar, sh.id::text, sh.share_config ->> 'slug'`

const contactAgentAvailableExpr = `(
	sh.visibility = 'link' OR (
		sh.visibility = 'card' AND EXISTS (
			SELECT 1 FROM agent_share_grants g
			WHERE g.share_id = sh.id AND g.user_id = %s AND g.revoked_at IS NULL
		)
	)
)`

func scanContactUserProfile(row rowScanner) (*ContactUserProfileRecord, error) {
	var (
		rec                ContactUserProfileRecord
		username, fullName sql.NullString
		avatar             sql.NullString
	)
	if err := row.Scan(&rec.ID, &username, &fullName, &avatar); err != nil {
		return nil, err
	}
	rec.Username = nullableString(username)
	rec.FullName = nullableString(fullName)
	rec.Avatar = nullableString(avatar)
	return &rec, nil
}

func scanContactAgentProfile(row rowScanner) (*ContactAgentProfileRecord, error) {
	var (
		rec                                   ContactAgentProfileRecord
		avatar, backgroundColor, description  sql.NullString
		name, slug, title                     sql.NullString
		ownerID, ownerUsername, ownerFullName sql.NullString
		ownerAvatar, shareID, shareSlug       sql.NullString
	)
	if err := row.Scan(
		&rec.AgentID, &avatar, &backgroundColor, &description, &name, &slug, &title,
		&ownerID, &ownerUsername, &ownerFullName, &ownerAvatar, &shareID, &shareSlug,
	); err != nil {
		return nil, err
	}
	rec.Avatar = nullableString(avatar)
	rec.BackgroundColor = nullableString(backgroundColor)
	rec.Description = nullableString(description)
	if name.Valid && strings.TrimSpace(name.String) != "" {
		trimmed := strings.TrimSpace(name.String)
		rec.Name = &trimmed
	}
	rec.Title = nullableString(title)
	rec.Slug = nullableString(shareSlug)
	if shareID.Valid {
		rec.ShareID = shareID.String
	}
	owner := &ContactUserProfileRecord{
		ID:       "",
		Username: nullableString(ownerUsername),
		FullName: nullableString(ownerFullName),
		Avatar:   nullableString(ownerAvatar),
	}
	if ownerID.Valid {
		owner.ID = ownerID.String
	}
	rec.Owner = owner
	return &rec, nil
}

func scanContactAgentProfileWithStatus(
	row rowScanner,
) (*ContactAgentProfileRecord, bool, error) {
	var (
		rec                                   ContactAgentProfileRecord
		avatar, backgroundColor, description  sql.NullString
		name, slug, title                     sql.NullString
		ownerID, ownerUsername, ownerFullName sql.NullString
		ownerAvatar, shareID, shareSlug       sql.NullString
		admits, isDeleted                     sql.NullBool
	)
	if err := row.Scan(
		&rec.AgentID, &avatar, &backgroundColor, &description, &name, &slug, &title,
		&ownerID, &ownerUsername, &ownerFullName, &ownerAvatar, &shareID, &shareSlug,
		&admits, &isDeleted,
	); err != nil {
		return nil, false, err
	}
	rec.Avatar = nullableString(avatar)
	rec.BackgroundColor = nullableString(backgroundColor)
	rec.Description = nullableString(description)
	if name.Valid && strings.TrimSpace(name.String) != "" {
		trimmed := strings.TrimSpace(name.String)
		rec.Name = &trimmed
	}
	rec.Title = nullableString(title)
	rec.Slug = nullableString(shareSlug)
	if shareID.Valid {
		rec.ShareID = shareID.String
	}
	owner := &ContactUserProfileRecord{
		ID:       "",
		Username: nullableString(ownerUsername),
		FullName: nullableString(ownerFullName),
		Avatar:   nullableString(ownerAvatar),
	}
	if ownerID.Valid {
		owner.ID = ownerID.String
	}
	rec.Owner = owner
	available := admits.Valid && admits.Bool && !(isDeleted.Valid && isDeleted.Bool)
	return &rec, available, nil
}

func (s *ContactStore) activeMemberRole(
	ctx context.Context,
	q dbTX,
	workspaceID, userID string,
) (string, bool, error) {
	var role string
	err := q.QueryRowContext(ctx, `
		SELECT role FROM workspace_members
		WHERE workspace_id = $1 AND user_id = $2 AND deleted_at IS NULL
		LIMIT 1`, workspaceID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, mapDBError("contact active workspace member", ctx, err)
	}
	return role, true, nil
}

func (s *ContactStore) isActiveMember(
	ctx context.Context,
	q dbTX,
	workspaceID, userID string,
) (bool, error) {
	_, ok, err := s.activeMemberRole(ctx, q, workspaceID, userID)
	return ok, err
}

func workspaceRoleRank(role string) int {
	switch strings.TrimSpace(role) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "member":
		return 2
	case "viewer":
		return 1
	default:
		return 0
	}
}

func (s *ContactStore) scopeRole(ctx context.Context) (string, string, error) {
	if s.workspaceID == "" {
		return ContactScopeRolePersonal, "", nil
	}
	role, ok, err := s.activeMemberRole(ctx, s.db, s.workspaceID, s.userID)
	if err != nil {
		return "", "", err
	}
	if ok {
		return ContactScopeRoleMember, role, nil
	}
	var one int
	err = s.db.QueryRowContext(ctx, `
		SELECT 1 FROM user_contacts
		WHERE type = 'user' AND workspace_id = $1 AND user_id = $2
		LIMIT 1`, s.workspaceID, s.userID).Scan(&one)
	if err == nil {
		return ContactScopeRoleExternal, "", nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", contactForbiddenError(
			"contact scope role", "not a member or external contact of this workspace")
	}
	return "", "", mapDBError("contact scope role", ctx, err)
}

func (s *ContactStore) requireScopeRole(ctx context.Context, op string) (string, string, error) {
	if err := s.requireUser(); err != nil {
		return "", "", err
	}
	if err := contextError(op, ctx); err != nil {
		return "", "", err
	}
	return s.scopeRole(ctx)
}

func (s *ContactStore) requireMemberRole(
	ctx context.Context,
	op, minRole string,
) (string, string, error) {
	role, memberRole, err := s.requireScopeRole(ctx, op)
	if err != nil {
		return "", "", err
	}
	if role != ContactScopeRoleMember || workspaceRoleRank(memberRole) < workspaceRoleRank(minRole) {
		return "", "", contactForbiddenError(op, "workspace member role is insufficient")
	}
	return role, memberRole, nil
}

func (s *ContactStore) isExternalUser(
	ctx context.Context,
	q dbTX,
	workspaceID, userID string,
) (bool, error) {
	isMember, err := s.isActiveMember(ctx, q, workspaceID, userID)
	if err != nil {
		return false, err
	}
	if isMember {
		return false, nil
	}
	var one int
	err = q.QueryRowContext(ctx, `
		SELECT 1 FROM user_contacts
		WHERE type = 'user' AND workspace_id = $1 AND user_id = $2
		LIMIT 1`, workspaceID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("contact external check", ctx, err)
	}
	return true, nil
}

func (s *ContactStore) loadUserProfile(
	ctx context.Context,
	q dbTX,
	userID string,
) (*ContactUserProfileRecord, error) {
	row := q.QueryRowContext(ctx,
		`SELECT `+contactUserProfileColumns+` FROM users u WHERE u.id = $1 LIMIT 1`, userID)
	rec, err := scanContactUserProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("load contact user profile", ctx, err)
	}
	return rec, nil
}

func (s *ContactStore) loadAgentProfile(
	ctx context.Context,
	q dbTX,
	agentID string,
) (*ContactAgentProfileRecord, bool, error) {
	callerExpr := "$2"
	query := `SELECT ` + contactAgentProfileColumns + `,
		` + strings.ReplaceAll(contactAgentAvailableExpr, "%s", callerExpr) + `,
		COALESCE(ag.is_deleted, false)
		FROM agents ag
		JOIN agent_shares sh ON sh.agent_id = ag.id
		LEFT JOIN users ow ON ow.id = ag.user_id
		WHERE ag.id = $1
		LIMIT 1`
	rec, available, err := scanContactAgentProfileWithStatus(
		q.QueryRowContext(ctx, query, agentID, s.userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, mapDBError("load contact agent profile", ctx, err)
	}
	return rec, available, nil
}

func (s *ContactStore) hydrateContacts(ctx context.Context, items []*ContactRecord) error {
	for _, rec := range items {
		if rec == nil {
			continue
		}
		switch rec.Type {
		case "user":
			if rec.ContactUserID != nil {
				profile, err := s.loadUserProfile(ctx, s.db, *rec.ContactUserID)
				if err != nil {
					return err
				}
				rec.UserProfile = profile
				if s.workspaceID != "" {
					var one int
					err := s.db.QueryRowContext(ctx, `
						SELECT 1 FROM user_contacts
						WHERE type = 'user' AND workspace_id = $1
							AND user_id = $2 AND contact_user_id = $3
						LIMIT 1`, s.workspaceID, s.userID, *rec.ContactUserID).Scan(&one)
					if err == nil {
						rec.ExternalOpenedToMe = true
					} else if !errors.Is(err, sql.ErrNoRows) {
						return mapDBError("hydrate contact external flag", ctx, err)
					}
				}
			}
		case "agent":
			if rec.AgentID != nil {
				profile, available, err := s.loadAgentProfile(ctx, s.db, *rec.AgentID)
				if err != nil {
					return err
				}
				rec.AgentProfile = profile
				rec.AgentAvailable = available
			}
		}
	}
	return nil
}

func (s *ContactStore) contactScopeCondition(b *queryBuilder, table string) string {
	if s.workspaceID == "" {
		return table + ".workspace_id IS NULL"
	}
	return table + ".workspace_id = " + b.add(s.workspaceID)
}

func (s *ContactStore) listOwnPeople(
	ctx context.Context,
	role string,
) ([]*AddressBookItemRecord, error) {
	b := &queryBuilder{}
	conditions := []string{
		"uc.type = 'user'",
		s.contactScopeCondition(b, "uc"),
		"uc.user_id = " + b.add(s.userID),
	}
	if role == ContactScopeRoleExternal {
		conditions = append(conditions, `EXISTS (
			SELECT 1 FROM workspace_members wm
			WHERE wm.workspace_id = `+b.add(s.workspaceID)+`
				AND wm.user_id = uc.contact_user_id AND wm.deleted_at IS NULL
		)`)
	}
	query := `
		SELECT uc.created_at, uc.id::text, uc.workspace_id, uc.remark,
			` + contactUserProfileColumns + `
		FROM user_contacts uc
		JOIN users u ON u.id = uc.contact_user_id
		WHERE ` + strings.Join(conditions, " AND ") + `
		ORDER BY uc.created_at DESC, uc.id ASC`
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("list contact people", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*AddressBookItemRecord, 0)
	for rows.Next() {
		var (
			createdAt                  time.Time
			contactID                  string
			workspaceID, remark        sql.NullString
			profile                    ContactUserProfileRecord
			username, fullName, avatar sql.NullString
		)
		if err := rows.Scan(&createdAt, &contactID, &workspaceID, &remark,
			&profile.ID, &username, &fullName, &avatar); err != nil {
			return nil, mapDBError("scan contact people", ctx, err)
		}
		profile.Username = nullableString(username)
		profile.FullName = nullableString(fullName)
		profile.Avatar = nullableString(avatar)
		items = append(items, &AddressBookItemRecord{
			Type:        "user",
			User:        &profile,
			CreatedAt:   createdAt,
			Remark:      nullableString(remark),
			ContactID:   contactID,
			WorkspaceID: nullableString(workspaceID),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate contact people", ctx, err)
	}
	return items, nil
}

func (s *ContactStore) listExternals(ctx context.Context) ([]*AddressBookItemRecord, error) {
	b := &queryBuilder{}
	query := `
		SELECT uc.created_at, uc.id::text, uc.workspace_id, uc.remark, uc.user_id,
			` + contactUserProfileColumns + `
		FROM user_contacts uc
		JOIN users u ON u.id = uc.contact_user_id
		WHERE uc.type = 'user'
			AND uc.workspace_id = ` + b.add(s.workspaceID) + `
			AND NOT EXISTS (
				SELECT 1 FROM workspace_members wm
				WHERE wm.workspace_id = uc.workspace_id
					AND wm.user_id = uc.contact_user_id
					AND wm.deleted_at IS NULL
			)
		ORDER BY uc.created_at ASC, uc.id ASC`
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("list contact externals", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	byUser := make(map[string]*AddressBookItemRecord)
	order := make([]string, 0)
	for rows.Next() {
		var (
			createdAt                  time.Time
			contactID                  string
			workspaceID, remark        sql.NullString
			pairedUser                 string
			profile                    ContactUserProfileRecord
			username, fullName, avatar sql.NullString
		)
		if err := rows.Scan(&createdAt, &contactID, &workspaceID, &remark, &pairedUser,
			&profile.ID, &username, &fullName, &avatar); err != nil {
			return nil, mapDBError("scan contact externals", ctx, err)
		}
		profile.Username = nullableString(username)
		profile.FullName = nullableString(fullName)
		profile.Avatar = nullableString(avatar)
		item, exists := byUser[profile.ID]
		if !exists {
			item = &AddressBookItemRecord{
				Type:        "user",
				User:        &profile,
				External:    true,
				CreatedAt:   createdAt,
				ContactID:   contactID,
				WorkspaceID: nullableString(workspaceID),
			}
			byUser[profile.ID] = item
			order = append(order, profile.ID)
		}
		if pairedUser == s.userID {
			item.OpenedToMe = true
			item.ContactID = contactID
			item.Remark = nullableString(remark)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate contact externals", ctx, err)
	}
	items := make([]*AddressBookItemRecord, 0, len(order))
	for i := len(order) - 1; i >= 0; i-- {
		items = append(items, byUser[order[i]])
	}
	return items, nil
}

func (s *ContactStore) listAgentEntries(
	ctx context.Context,
	role string,
) ([]*AddressBookItemRecord, error) {
	b := &queryBuilder{}
	conditions := []string{"uc.type = 'agent'"}
	if s.workspaceID == "" {
		conditions = append(conditions,
			"uc.workspace_id IS NULL",
			"uc.user_id = "+b.add(s.userID))
	} else {
		conditions = append(conditions, "uc.workspace_id = "+b.add(s.workspaceID))
	}
	query := `
		SELECT uc.created_at, uc.id::text, uc.workspace_id, uc.remark,
			` + contactAgentProfileColumns + `,
			` + strings.ReplaceAll(contactAgentAvailableExpr, "%s", b.add(s.userID)) + `,
			COALESCE(ag.is_deleted, false)
		FROM user_contacts uc
		JOIN agents ag ON ag.id = uc.agent_id
		JOIN agent_shares sh ON sh.agent_id = ag.id
		LEFT JOIN users ow ON ow.id = ag.user_id
		WHERE ` + strings.Join(conditions, " AND ") + `
		ORDER BY uc.created_at DESC, uc.id ASC`
	rows, err := s.db.QueryContext(ctx, query, b.args...)
	if err != nil {
		return nil, mapDBError("list contact agents", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]*AddressBookItemRecord, 0)
	for rows.Next() {
		var (
			createdAt                             time.Time
			contactID                             string
			workspaceID, remark                   sql.NullString
			profile                               ContactAgentProfileRecord
			avatar, backgroundColor, description  sql.NullString
			name, slug, title                     sql.NullString
			ownerID, ownerUsername, ownerFullName sql.NullString
			ownerAvatar, shareID, shareSlug       sql.NullString
			admits, isDeleted                     sql.NullBool
		)
		if err := rows.Scan(&createdAt, &contactID, &workspaceID, &remark,
			&profile.AgentID, &avatar, &backgroundColor, &description, &name, &slug, &title,
			&ownerID, &ownerUsername, &ownerFullName, &ownerAvatar, &shareID, &shareSlug,
			&admits, &isDeleted); err != nil {
			return nil, mapDBError("scan contact agents", ctx, err)
		}
		profile.Avatar = nullableString(avatar)
		profile.BackgroundColor = nullableString(backgroundColor)
		profile.Description = nullableString(description)
		if name.Valid && strings.TrimSpace(name.String) != "" {
			trimmed := strings.TrimSpace(name.String)
			profile.Name = &trimmed
		}
		profile.Title = nullableString(title)
		profile.Slug = nullableString(shareSlug)
		if shareID.Valid {
			profile.ShareID = shareID.String
		}
		owner := &ContactUserProfileRecord{
			Username: nullableString(ownerUsername),
			FullName: nullableString(ownerFullName),
			Avatar:   nullableString(ownerAvatar),
		}
		if ownerID.Valid {
			owner.ID = ownerID.String
		}
		profile.Owner = owner
		available := admits.Valid && admits.Bool && !(isDeleted.Valid && isDeleted.Bool)
		items = append(items, &AddressBookItemRecord{
			Type:        "agent",
			Agent:       &profile,
			Available:   available,
			CreatedAt:   createdAt,
			Remark:      nullableString(remark),
			ContactID:   contactID,
			WorkspaceID: nullableString(workspaceID),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate contact agents", ctx, err)
	}
	return items, nil
}

// ListAddressBook returns the aggregated address book of the active scope,
// mirroring ContactModel.list.
func (s *ContactStore) ListAddressBook(ctx context.Context) ([]*AddressBookItemRecord, error) {
	role, _, err := s.requireScopeRole(ctx, "list address book")
	if err != nil {
		return nil, err
	}
	var userItems []*AddressBookItemRecord
	if role == ContactScopeRoleMember {
		userItems, err = s.listExternals(ctx)
	} else {
		userItems, err = s.listOwnPeople(ctx, role)
	}
	if err != nil {
		return nil, err
	}
	agentItems := make([]*AddressBookItemRecord, 0)
	if role != ContactScopeRoleExternal {
		agentItems, err = s.listAgentEntries(ctx, role)
		if err != nil {
			return nil, err
		}
	}
	items := make([]*AddressBookItemRecord, 0, len(userItems)+len(agentItems))
	items = append(items, userItems...)
	items = append(items, agentItems...)
	return items, nil
}

func (s *ContactStore) hasUserContact(
	ctx context.Context,
	q dbTX,
	role, otherUserID string,
) (bool, error) {
	b := &queryBuilder{}
	conditions := []string{
		"type = 'user'",
		"user_id = " + b.add(s.userID),
		"contact_user_id = " + b.add(otherUserID),
	}
	if s.workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	}
	if role == ContactScopeRoleExternal {
		conditions = append(conditions, `EXISTS (
			SELECT 1 FROM workspace_members wm
			WHERE wm.workspace_id = `+b.add(s.workspaceID)+`
				AND wm.user_id = user_contacts.contact_user_id AND wm.deleted_at IS NULL
		)`)
	}
	var one int
	err := q.QueryRowContext(ctx,
		`SELECT 1 FROM user_contacts WHERE `+strings.Join(conditions, " AND ")+` LIMIT 1`,
		b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check contact relation", ctx, err)
	}
	return true, nil
}

func (s *ContactStore) hasAgentContact(
	ctx context.Context,
	q dbTX,
	role, agentID string,
) (bool, error) {
	b := &queryBuilder{}
	conditions := []string{
		"type = 'agent'",
		"agent_id = " + b.add(agentID),
	}
	if s.workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL", "user_id = "+b.add(s.userID))
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	}
	if role == ContactScopeRoleExternal {
		return false, nil
	}
	var one int
	err := q.QueryRowContext(ctx,
		`SELECT 1 FROM user_contacts WHERE `+strings.Join(conditions, " AND ")+` LIMIT 1`,
		b.args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError("check agent contact relation", ctx, err)
	}
	return true, nil
}

func (s *ContactStore) contactRelation(
	ctx context.Context,
	role, memberRole, otherUserID string,
) (string, error) {
	if otherUserID == s.userID {
		return "self", nil
	}
	if role == ContactScopeRoleMember {
		isMember, err := s.isActiveMember(ctx, s.db, s.workspaceID, otherUserID)
		if err != nil {
			return "", err
		}
		if isMember {
			return "member", nil
		}
	}
	isContact, err := s.hasUserContact(ctx, s.db, role, otherUserID)
	if err != nil {
		return "", err
	}
	if isContact {
		return "contact", nil
	}
	b := &queryBuilder{}
	conditions := []string{
		"status = 'pending'",
	}
	if s.workspaceID == "" {
		conditions = append(conditions, "workspace_id IS NULL")
	} else {
		conditions = append(conditions, "workspace_id = "+b.add(s.workspaceID))
	}
	conditions = append(conditions, `(
		(requester_id = `+b.add(s.userID)+` AND addressee_id = `+b.add(otherUserID)+`)
		OR (requester_id = `+b.add(otherUserID)+` AND addressee_id = `+b.add(s.userID)+`)
	)`)
	var requesterID string
	err = s.db.QueryRowContext(ctx,
		`SELECT requester_id FROM user_contact_requests WHERE `+strings.Join(conditions, " AND ")+
			` LIMIT 1`, b.args...).Scan(&requesterID)
	if errors.Is(err, sql.ErrNoRows) {
		return "none", nil
	}
	if err != nil {
		return "", mapDBError("check contact request relation", ctx, err)
	}
	if requesterID == s.userID {
		return "request_sent", nil
	}
	return "request_received", nil
}

// ContactRelation returns the caller's relation to another person in the
// active scope.
func (s *ContactStore) ContactRelation(ctx context.Context, userID string) (string, error) {
	role, memberRole, err := s.requireScopeRole(ctx, "contact relation")
	if err != nil {
		return "", err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", invalidInputError("contact relation", "user id is required")
	}
	return s.contactRelation(ctx, role, memberRole, userID)
}

func (s *ContactStore) getScopeRoleInfo(ctx context.Context) (string, string, error) {
	role, memberRole, err := s.requireScopeRole(ctx, "contact scope role")
	if err != nil {
		return "", "", err
	}
	return role, memberRole, nil
}

// ScopeRole returns the caller's role in the active scope plus the raw member
// role when the caller is an active workspace member.
func (s *ContactStore) ScopeRole(ctx context.Context) (string, string, error) {
	return s.getScopeRoleInfo(ctx)
}

func (s *ContactStore) findLinkShare(
	ctx context.Context,
	q dbTX,
	handle string,
) (*ContactAgentProfileRecord, error) {
	key := parseContactHandle(handle)
	if key == "" {
		return nil, nil
	}
	var (
		row *sql.Row
	)
	if isValidUUIDString(key) {
		row = q.QueryRowContext(ctx, `
			SELECT `+contactAgentProfileColumns+`
			FROM agent_shares sh
			JOIN agents ag ON ag.id = sh.agent_id
			LEFT JOIN users ow ON ow.id = ag.user_id
			WHERE sh.id = $1::uuid AND sh.visibility = 'link'
				AND ag.deleted_at IS NULL AND ag.is_deleted IS NOT TRUE
			LIMIT 1`, key)
	} else {
		row = q.QueryRowContext(ctx, `
			SELECT `+contactAgentProfileColumns+`
			FROM agent_shares sh
			JOIN agents ag ON ag.id = sh.agent_id
			LEFT JOIN users ow ON ow.id = ag.user_id
			WHERE sh.share_config ->> 'slug' = $1 AND sh.visibility = 'link'
				AND ag.deleted_at IS NULL AND ag.is_deleted IS NOT TRUE
			LIMIT 1`, strings.ToLower(key))
	}
	profile, err := scanContactAgentProfile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapDBError("find agent link share", ctx, err)
	}
	return profile, nil
}

func parseContactHandle(query string) string {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return ""
	}
	if idx := strings.Index(trimmed, "/a/"); idx >= 0 {
		rest := trimmed[idx+3:]
		if cut := strings.IndexAny(rest, "/?# \t\r\n"); cut >= 0 {
			rest = rest[:cut]
		}
		if decoded, err := url.PathUnescape(rest); err == nil {
			rest = decoded
		}
		trimmed = rest
	}
	trimmed = strings.TrimPrefix(trimmed, "@")
	return trimmed
}

func (s *ContactStore) searchResultRelation(
	ctx context.Context,
	role string,
	agentID, ownerID string,
) (string, error) {
	if ownerID == s.userID {
		return "self", nil
	}
	hasContact, err := s.hasAgentContact(ctx, s.db, role, agentID)
	if err != nil {
		return "", err
	}
	if hasContact {
		return "contact", nil
	}
	return "none", nil
}

// SearchContacts mirrors ContactModel.search: exact username and Agent link
// share lookup, with no fuzzy enumeration.
func (s *ContactStore) SearchContacts(
	ctx context.Context,
	query string,
) ([]*ContactSearchResultRecord, error) {
	role, memberRole, err := s.requireScopeRole(ctx, "search contacts")
	if err != nil {
		return nil, err
	}
	handle := parseContactHandle(query)
	if handle == "" || role == ContactScopeRoleExternal {
		return []*ContactSearchResultRecord{}, nil
	}
	results := make([]*ContactSearchResultRecord, 0, 2)
	person, err := scanContactUserProfile(s.db.QueryRowContext(ctx, `
		SELECT `+contactUserProfileColumns+`
		FROM users u
		WHERE lower(u.username) = lower($1)
		LIMIT 1`, handle))
	if err == nil {
		relation, relErr := s.contactRelation(ctx, role, memberRole, person.ID)
		if relErr != nil {
			return nil, relErr
		}
		results = append(results, &ContactSearchResultRecord{
			Type:     "user",
			Relation: relation,
			User:     person,
		})
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, mapDBError("search contact user", ctx, err)
	}

	agent, err := s.findLinkShare(ctx, s.db, handle)
	if err != nil {
		return nil, err
	}
	if agent != nil {
		relation, relErr := s.searchResultRelation(ctx, role, agent.AgentID, agent.Owner.ID)
		if relErr != nil {
			return nil, relErr
		}
		results = append(results, &ContactSearchResultRecord{
			Type:     "agent",
			Relation: relation,
			Agent:    agent,
		})
	}
	return results, nil
}

// ResolveAgentShare resolves a link share handle to its profile and relation.
func (s *ContactStore) ResolveAgentShare(
	ctx context.Context,
	share string,
) (*ContactAgentProfileRecord, string, error) {
	role, _, err := s.requireScopeRole(ctx, "resolve agent share")
	if err != nil {
		return nil, "", err
	}
	share = strings.TrimSpace(share)
	if share == "" {
		return nil, "", invalidInputError("resolve agent share", "share is required")
	}
	agent, err := s.findLinkShare(ctx, s.db, share)
	if err != nil {
		return nil, "", err
	}
	if agent == nil {
		return nil, "", contactNotFoundError(
			"resolve agent share", ErrContactShareNotFound, "agent share not found")
	}
	relation, err := s.searchResultRelation(ctx, role, agent.AgentID, agent.Owner.ID)
	if err != nil {
		return nil, "", err
	}
	return agent, relation, nil
}

// ListPeople mirrors ContactModel.listPeople.
func (s *ContactStore) ListPeople(
	ctx context.Context,
	limit int,
	query *string,
) (ListPeopleResult, error) {
	role, _, err := s.requireScopeRole(ctx, "list people")
	if err != nil {
		return ListPeopleResult{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		return ListPeopleResult{}, invalidInputError("list people", "limit must be between 1 and 100")
	}
	search := ""
	if query != nil {
		search = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(*query), "@"))
	}
	matches := func(profile *ContactUserProfileRecord) bool {
		if search == "" {
			return true
		}
		if profile == nil {
			return false
		}
		if profile.FullName != nil && strings.Contains(strings.ToLower(*profile.FullName), search) {
			return true
		}
		if profile.Username != nil && strings.Contains(strings.ToLower(*profile.Username), search) {
			return true
		}
		return false
	}

	var contactItems []*AddressBookItemRecord
	if role == ContactScopeRoleMember {
		contactItems, err = s.listExternals(ctx)
		if err != nil {
			return ListPeopleResult{}, err
		}
	} else {
		contactItems, err = s.listOwnPeople(ctx, role)
		if err != nil {
			return ListPeopleResult{}, err
		}
	}
	contacts := make([]*ContactUserProfileRecord, 0, len(contactItems))
	for _, item := range contactItems {
		if role == ContactScopeRoleMember && !item.OpenedToMe {
			continue
		}
		if matches(item.User) {
			contacts = append(contacts, item.User)
		}
	}

	members := make([]*ContactUserProfileRecord, 0)
	if role == ContactScopeRoleMember {
		b := &queryBuilder{}
		conditions := []string{
			"wm.workspace_id = " + b.add(s.workspaceID),
			"wm.deleted_at IS NULL",
			"wm.user_id <> " + b.add(s.userID),
		}
		if search != "" {
			pattern := "%" + escapeLikePattern(search) + "%"
			conditions = append(conditions, `(
				COALESCE(u.full_name, '') ILIKE `+b.add(pattern)+` ESCAPE '\'
				OR COALESCE(u.username, '') ILIKE `+b.add(pattern)+` ESCAPE '\'
			)`)
		}
		args := append([]any(nil), b.args...)
		limitPlaceholder := ""
		if len(args) == 0 {
			limitPlaceholder = "$1"
			args = append(args, limit+1)
		} else {
			limitPlaceholder = "$" + itoa(len(args)+1)
			args = append(args, limit+1)
		}
		rows, err := s.db.QueryContext(ctx, `
			SELECT `+contactUserProfileColumns+`
			FROM workspace_members wm
			JOIN users u ON u.id = wm.user_id
			WHERE `+strings.Join(conditions, " AND ")+`
			ORDER BY u.full_name ASC, u.username ASC, u.id ASC
			LIMIT `+limitPlaceholder, args...)
		if err != nil {
			return ListPeopleResult{}, mapDBError("list workspace member people", ctx, err)
		}
		for rows.Next() {
			profile, scanErr := scanContactUserProfile(rows)
			if scanErr != nil {
				_ = rows.Close()
				return ListPeopleResult{}, mapDBError("scan workspace member people", ctx, scanErr)
			}
			members = append(members, profile)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			_ = rows.Close()
			return ListPeopleResult{}, mapDBError("iterate workspace member people", ctx, rowsErr)
		}
		_ = rows.Close()
	}

	people := make([]*ContactUserProfileRecord, 0, len(members)+len(contacts))
	people = append(people, members...)
	people = append(people, contacts...)
	hasMore := len(people) > limit
	if hasMore {
		people = people[:limit]
	}
	return ListPeopleResult{People: people, HasMore: hasMore}, nil
}

func escapeLikePattern(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(value)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	pos := len(digits)
	for value > 0 {
		pos--
		digits[pos] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[pos:])
}

// ContactProfile mirrors ContactModel.userProfile: public profile, relation
// and the link shares the person owns.
func (s *ContactStore) ContactProfile(
	ctx context.Context,
	userID string,
) (*ContactProfileRecord, error) {
	role, memberRole, err := s.requireScopeRole(ctx, "contact profile")
	if err != nil {
		return nil, err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, invalidInputError("contact profile", "user id is required")
	}
	user, err := s.loadUserProfile(ctx, s.db, userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, contactNotFoundError(
			"contact profile", ErrContactUserNotFound, "user not found")
	}
	relation, err := s.contactRelation(ctx, role, memberRole, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+contactAgentProfileColumns+`
		FROM agent_shares sh
		JOIN agents ag ON ag.id = sh.agent_id
		LEFT JOIN users ow ON ow.id = ag.user_id
		WHERE ag.user_id = $1 AND sh.visibility = 'link'
			AND ag.deleted_at IS NULL AND ag.is_deleted IS NOT TRUE
		ORDER BY sh.created_at DESC, sh.id ASC`, userID)
	if err != nil {
		return nil, mapDBError("list shared agents", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	agents := make([]*ContactAgentProfileRecord, 0)
	for rows.Next() {
		agent, scanErr := scanContactAgentProfile(rows)
		if scanErr != nil {
			return nil, mapDBError("scan shared agents", ctx, scanErr)
		}
		agents = append(agents, agent)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate shared agents", ctx, err)
	}
	return &ContactProfileRecord{User: user, Relation: relation, SharedAgents: agents}, nil
}

// ListExternalWorkspaces mirrors ContactModel.listExternalWorkspaces.
func (s *ContactStore) ListExternalWorkspaces(ctx context.Context) ([]*ContactWorkspaceRecord, error) {
	if err := s.requireUser(); err != nil {
		return nil, err
	}
	if err := contextError("list external workspaces", ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT w.id, w.name, w.avatar
		FROM user_contacts uc
		JOIN workspaces w ON w.id = uc.workspace_id
		JOIN workspace_members wm
			ON wm.workspace_id = uc.workspace_id
			AND wm.user_id = uc.contact_user_id
			AND wm.deleted_at IS NULL
		LEFT JOIN workspace_members my_membership
			ON my_membership.workspace_id = uc.workspace_id
			AND my_membership.user_id = $1
			AND my_membership.deleted_at IS NULL
		WHERE uc.user_id = $1
			AND uc.type = 'user'
			AND uc.workspace_id IS NOT NULL
			AND my_membership.user_id IS NULL
		ORDER BY w.name ASC, w.id ASC`, s.userID)
	if err != nil {
		return nil, mapDBError("list external workspaces", ctx, err)
	}
	defer func() { _ = rows.Close() }()
	workspaces := make([]*ContactWorkspaceRecord, 0)
	for rows.Next() {
		var (
			rec    ContactWorkspaceRecord
			avatar sql.NullString
		)
		if err := rows.Scan(&rec.ID, &rec.Name, &avatar); err != nil {
			return nil, mapDBError("scan external workspaces", ctx, err)
		}
		rec.Avatar = nullableString(avatar)
		workspaces = append(workspaces, &rec)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError("iterate external workspaces", ctx, err)
	}
	return workspaces, nil
}

// OpenToExternal mirrors ContactModel.openTo: a workspace member opens
// themselves to an external contact of the workspace, pairing both directions.
func (s *ContactStore) OpenToExternal(ctx context.Context, externalUserID string) error {
	if _, _, err := s.requireMemberRole(ctx, "open to external", "member"); err != nil {
		return err
	}
	externalUserID = strings.TrimSpace(externalUserID)
	if externalUserID == "" {
		return invalidInputError("open to external", "user id is required")
	}
	if externalUserID == s.userID {
		return contactNotFoundError(
			"open to external", ErrContactNotFound, "external contact not found")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin open to external transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	external, err := s.isExternalUser(ctx, tx, s.workspaceID, externalUserID)
	if err != nil {
		return err
	}
	if !external {
		return contactNotFoundError(
			"open to external", ErrContactNotFound, "external contact not found")
	}
	now := s.now()
	for _, pair := range [][2]string{
		{s.userID, externalUserID},
		{externalUserID, s.userID},
	} {
		_, execErr := tx.ExecContext(ctx, `
			INSERT INTO user_contacts (
				user_id, workspace_id, type, contact_user_id, accessed_at, created_at, updated_at
			) VALUES ($1, $2, 'user', $3, $4, $4, $4)
			ON CONFLICT DO NOTHING`,
			pair[0], nullableStringArg(s.workspaceIDOrNil()), pair[1], now)
		if execErr != nil {
			return mapDBError("open to external insert pair", ctx, execErr)
		}
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit open to external", ctx, err)
	}
	return nil
}

// RemoveExternal mirrors ContactModel.removeExternal: an owner or admin
// removes an external contact, deleting every pairing and cancelling pending
// workspace invitations addressed to them.
func (s *ContactStore) RemoveExternal(ctx context.Context, externalUserID string) error {
	if _, _, err := s.requireMemberRole(ctx, "remove external", "admin"); err != nil {
		return err
	}
	externalUserID = strings.TrimSpace(externalUserID)
	if externalUserID == "" {
		return invalidInputError("remove external", "user id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError("begin remove external transaction", ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	external, err := s.isExternalUser(ctx, tx, s.workspaceID, externalUserID)
	if err != nil {
		return err
	}
	if !external {
		return contactNotFoundError(
			"remove external", ErrContactNotFound, "external contact not found")
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM user_contacts
		WHERE type = 'user' AND workspace_id = $1
			AND (user_id = $2 OR contact_user_id = $2)`,
		s.workspaceID, externalUserID); err != nil {
		return mapDBError("remove external delete contacts", ctx, err)
	}
	now := s.now()
	if _, err := tx.ExecContext(ctx, `
		UPDATE user_contact_requests
		SET status = 'cancelled', responded_at = $1, updated_at = $1
		WHERE workspace_id = $2 AND addressee_id = $3 AND status = 'pending'`,
		now, s.workspaceID, externalUserID); err != nil {
		return mapDBError("remove external cancel requests", ctx, err)
	}
	if err := tx.Commit(); err != nil {
		return mapDBError("commit remove external", ctx, err)
	}
	return nil
}
