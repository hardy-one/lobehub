package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Agent document provenance constants mirror packages/database/src/schemas/file.ts
// and packages/const/src/agentDocument.ts. Only documents created by the
// agent-document machinery are dedicated to an agent and may follow it;
// associated documents keep their owner.
const (
	agentDocumentSourcePrefix = "agent-document://"
	agentDocumentSourceType   = "agent"
	skillManagementSource     = "agent-signal:skill-management"
	skillManagementSourceType = "agent-signal"
	agentSkillTemplateID      = "agent-skill"
)

// transferTarget describes the destination scope of a cross-scope agent
// transfer. An empty workspaceID means the caller's personal scope.
type transferTarget struct {
	userID      string
	workspaceID string
	visibility  string
}

func isDedicatedAgentDocumentProvenance(source, sourceType string) bool {
	if sourceType != agentDocumentSourceType && sourceType != skillManagementSourceType {
		return false
	}
	return strings.HasPrefix(source, agentDocumentSourcePrefix) || source == skillManagementSource
}

func isDedicatedAgentDocumentForMoving(
	source, sourceType string,
	templateID sql.NullString,
	movingAgents map[string]struct{},
) bool {
	if !isDedicatedAgentDocumentProvenance(source, sourceType) {
		return false
	}
	if source == skillManagementSource {
		return templateID.Valid && templateID.String == agentSkillTemplateID
	}
	rest := strings.TrimPrefix(source, agentDocumentSourcePrefix)
	provenanceAgentID, _, _ := strings.Cut(rest, "/")
	_, ok := movingAgents[provenanceAgentID]
	return ok
}

// workspaceVisibilitySQL mirrors buildWorkspaceWhere for a table carrying
// user_id, workspace_id and visibility. liveTable adds the recycle-bin filter
// used by trash-aware tables.
func workspaceVisibilitySQL(
	b *queryBuilder,
	alias, userID, workspaceID string,
	liveTable bool,
) string {
	parts := make([]string, 0, 4)
	if workspaceID == "" {
		parts = append(parts,
			alias+".user_id = "+b.add(userID),
			alias+".workspace_id IS NULL",
		)
	} else {
		user := b.add(userID)
		parts = append(parts,
			alias+".workspace_id = "+b.add(workspaceID),
			fmt.Sprintf(
				"(%s.visibility IS NULL OR %s.visibility = 'public' OR (%s.visibility IN ('private', 'owner') AND %s.user_id = %s))",
				alias, alias, alias, alias, user,
			),
		)
	}
	if liveTable {
		parts = append(parts, alias+".is_deleted IS NOT TRUE")
	}
	return "(" + strings.Join(parts, " AND ") + ")"
}

func stringKeySet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

// rehomeAgentTransferCrossDomainTx re-homes the cross-domain dependencies of
// agents moved between personal and workspace scopes. Everything runs in the
// caller's transaction so a failure rolls back the agent move together with
// every re-homed row (baseline transferAgents).
func (s *AgentStore) rehomeAgentTransferCrossDomainTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agents []*AgentRecord,
	movedTopicIDs []string,
	movedTaskIDs []string,
	target transferTarget,
) error {
	if len(agents) == 0 {
		return nil
	}
	agentIDs := make([]string, 0, len(agents))
	for _, agent := range agents {
		agentIDs = append(agentIDs, agent.ID)
	}

	movedDocumentIDs, err := s.rehomeAgentDocumentsForTransferTx(
		ctx, tx, op, agentIDs, movedTopicIDs, movedTaskIDs, target,
	)
	if err != nil {
		return err
	}
	if err := s.rehomeAgentSpacesForTransferTx(
		ctx, tx, op, agentIDs, movedDocumentIDs, target,
	); err != nil {
		return err
	}
	if len(movedTopicIDs) > 0 {
		if err := splitTransferJunctionRows(
			ctx, tx, op, "topic_documents", "topic_id", movedTopicIDs,
			movedDocumentIDs, target, false,
		); err != nil {
			return err
		}
	}
	if len(movedTaskIDs) > 0 {
		if err := splitTransferJunctionRows(
			ctx, tx, op, "task_documents", "task_id", movedTaskIDs,
			movedDocumentIDs, target, true,
		); err != nil {
			return err
		}
	}
	if err := s.rehomeAgentExpertiseForTransferTx(ctx, tx, op, agentIDs, target); err != nil {
		return err
	}
	if err := s.rehomeAgentConnectorsForTransferTx(ctx, tx, op, agentIDs, target); err != nil {
		return err
	}
	return s.rehomeAgentQuotaForTransferTx(ctx, tx, op, agentIDs, target)
}

// rehomeAgentDocumentsForTransferTx implements the baseline
// moveAgentDocumentsForScopeTransfer split: dedicated agent-created documents
// follow the agent (binding + backing document + revision history), while
// associated documents stay in their scope and only lose the binding. The
// returned ids are the dedicated documents that actually moved.
func (s *AgentStore) rehomeAgentDocumentsForTransferTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	movedTopicIDs []string,
	movedTaskIDs []string,
	target transferTarget,
) ([]string, error) {
	if len(agentIDs) == 0 {
		return nil, nil
	}
	ib := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT ad.agent_id, ad.id::text, ad.template_id, ad.user_id, ad.document_id,
		       d.slug, d.source, d.source_type
		FROM agent_documents ad
		INNER JOIN documents d ON d.id = ad.document_id
		WHERE `+addInClause(ib, "ad.agent_id", agentIDs)+`
		ORDER BY ad.agent_id, ad.document_id, ad.id`, ib.args...)
	if err != nil {
		return nil, mapDBError(op, ctx, err)
	}
	type bindingRow struct {
		agentID       string
		bindingID     string
		templateID    sql.NullString
		bindingUserID string
		documentID    string
		slug          sql.NullString
		source        string
		sourceType    string
	}
	bindings := make([]bindingRow, 0)
	for rows.Next() {
		var row bindingRow
		var templateID, slug sql.NullString
		if scanErr := rows.Scan(
			&row.agentID, &row.bindingID, &templateID, &row.bindingUserID,
			&row.documentID, &slug, &row.source, &row.sourceType,
		); scanErr != nil {
			_ = rows.Close()
			return nil, mapDBError(op, ctx, scanErr)
		}
		row.templateID = templateID
		row.slug = slug
		bindings = append(bindings, row)
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return nil, mapDBError(op, ctx, iterErr)
	}
	if closeErr := rows.Close(); closeErr != nil {
		return nil, mapDBError(op, ctx, closeErr)
	}
	if len(bindings) == 0 {
		return nil, nil
	}

	movingAgents := stringKeySet(agentIDs)
	dedicatedCandidates := make([]bindingRow, 0)
	for _, row := range bindings {
		if isDedicatedAgentDocumentForMoving(
			row.source, row.sourceType, row.templateID, movingAgents,
		) {
			dedicatedCandidates = append(dedicatedCandidates, row)
		}
	}

	externallyBound := make(map[string]struct{})
	if len(dedicatedCandidates) > 0 {
		candidateDocIDs := uniqueStrings(func() []string {
			out := make([]string, 0, len(dedicatedCandidates))
			for _, row := range dedicatedCandidates {
				out = append(out, row.documentID)
			}
			return out
		}())

		ab := &queryBuilder{}
		externalAgentDocs, queryErr := queryStringColumn(ctx, tx, op, `
			SELECT DISTINCT document_id FROM agent_documents
			WHERE `+addInClause(ab, "document_id", candidateDocIDs)+`
			  AND `+notInCondition(ab, "agent_id", agentIDs), ab.args...)
		if queryErr != nil {
			return nil, queryErr
		}
		for _, docID := range externalAgentDocs {
			externallyBound[docID] = struct{}{}
		}

		if len(movedTopicIDs) == 0 {
			tb := &queryBuilder{}
			topicDocs, queryErr := queryStringColumn(ctx, tx, op, `
				SELECT DISTINCT document_id FROM topic_documents
				WHERE `+addInClause(tb, "document_id", candidateDocIDs), tb.args...)
			if queryErr != nil {
				return nil, queryErr
			}
			for _, docID := range topicDocs {
				externallyBound[docID] = struct{}{}
			}
		} else {
			tb := &queryBuilder{}
			topicDocs, queryErr := queryStringColumn(ctx, tx, op, `
				SELECT DISTINCT document_id FROM topic_documents
				WHERE `+addInClause(tb, "document_id", candidateDocIDs)+`
				  AND `+notInCondition(tb, "topic_id", movedTopicIDs), tb.args...)
			if queryErr != nil {
				return nil, queryErr
			}
			for _, docID := range topicDocs {
				externallyBound[docID] = struct{}{}
			}
		}

		if len(movedTaskIDs) == 0 {
			tb := &queryBuilder{}
			taskDocs, queryErr := queryStringColumn(ctx, tx, op, `
				SELECT DISTINCT document_id FROM task_documents
				WHERE `+addInClause(tb, "document_id", candidateDocIDs), tb.args...)
			if queryErr != nil {
				return nil, queryErr
			}
			for _, docID := range taskDocs {
				externallyBound[docID] = struct{}{}
			}
		} else {
			tb := &queryBuilder{}
			taskDocs, queryErr := queryStringColumn(ctx, tx, op, `
				SELECT DISTINCT document_id FROM task_documents
				WHERE `+addInClause(tb, "document_id", candidateDocIDs)+`
				  AND `+notInCondition(tb, "task_id", movedTaskIDs), tb.args...)
			if queryErr != nil {
				return nil, queryErr
			}
			for _, docID := range taskDocs {
				externallyBound[docID] = struct{}{}
			}
		}
	}

	movable := make(map[string]struct{}, len(dedicatedCandidates))
	for _, row := range dedicatedCandidates {
		if _, bound := externallyBound[row.documentID]; bound {
			continue
		}
		movable[row.documentID] = struct{}{}
	}
	if err := dropSplitDocumentTrees(ctx, tx, op, movable); err != nil {
		return nil, err
	}

	dedicated := make([]bindingRow, 0)
	dedicatedBindingIDs := make(map[string]struct{})
	for _, row := range dedicatedCandidates {
		if _, ok := movable[row.documentID]; !ok {
			continue
		}
		dedicated = append(dedicated, row)
		dedicatedBindingIDs[row.bindingID] = struct{}{}
	}
	associated := make([]bindingRow, 0)
	for _, row := range bindings {
		if _, ok := dedicatedBindingIDs[row.bindingID]; !ok {
			associated = append(associated, row)
		}
	}

	keptByPair := make(map[string]string)
	duplicateBindingIDs := make([]string, 0)
	for _, row := range dedicated {
		pair := row.agentID + ":" + row.documentID
		kept, exists := keptByPair[pair]
		if !exists {
			keptByPair[pair] = row.bindingID
			continue
		}
		if row.bindingUserID == target.userID {
			duplicateBindingIDs = append(duplicateBindingIDs, kept)
			keptByPair[pair] = row.bindingID
		} else {
			duplicateBindingIDs = append(duplicateBindingIDs, row.bindingID)
		}
	}

	bindingsToDelete := make([]string, 0, len(associated)+len(duplicateBindingIDs))
	for _, row := range associated {
		bindingsToDelete = append(bindingsToDelete, row.bindingID)
	}
	bindingsToDelete = append(bindingsToDelete, duplicateBindingIDs...)
	if len(bindingsToDelete) > 0 {
		db := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM agent_documents WHERE `+addInClause(db, "id::text", bindingsToDelete),
			db.args...); err != nil {
			return nil, err
		}
	}
	keptBindingIDs := make([]string, 0, len(keptByPair))
	for _, bindingID := range keptByPair {
		keptBindingIDs = append(keptBindingIDs, bindingID)
	}
	if len(keptBindingIDs) > 0 {
		ub := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE agent_documents
			SET user_id = `+ub.add(target.userID)+`,
				workspace_id = `+ub.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
			WHERE `+addInClause(ub, "id::text", keptBindingIDs), ub.args...); err != nil {
			return nil, err
		}
	}

	dedicatedDocIDs := uniqueStrings(func() []string {
		out := make([]string, 0, len(dedicated))
		for _, row := range dedicated {
			out = append(out, row.documentID)
		}
		return out
	}())
	if len(dedicatedDocIDs) == 0 {
		return nil, nil
	}

	slugged := make(map[string]string)
	for _, row := range dedicated {
		if row.slug.Valid && row.slug.String != "" {
			slugged[row.documentID] = row.slug.String
		}
	}
	conflictedDocIDs := make(map[string]struct{})
	if len(slugged) > 0 {
		slugs := make([]string, 0, len(slugged))
		seenSlug := make(map[string]struct{}, len(slugged))
		for _, slug := range slugged {
			if _, ok := seenSlug[slug]; ok {
				continue
			}
			seenSlug[slug] = struct{}{}
			slugs = append(slugs, slug)
		}
		cb := &queryBuilder{}
		conditions := []string{
			addInClause(cb, "slug", slugs),
			notInCondition(cb, "id", dedicatedDocIDs),
		}
		if target.workspaceID != "" {
			conditions = append(conditions, "workspace_id = "+cb.add(target.workspaceID))
		} else {
			conditions = append(conditions,
				"workspace_id IS NULL",
				"user_id = "+cb.add(target.userID),
			)
		}
		takenSlugs, queryErr := queryStringColumn(ctx, tx, op,
			"SELECT slug FROM documents WHERE "+joinAnd(conditions), cb.args...)
		if queryErr != nil {
			return nil, queryErr
		}
		taken := stringKeySet(takenSlugs)
		for docID, slug := range slugged {
			if _, takenSlug := taken[slug]; takenSlug {
				conflictedDocIDs[docID] = struct{}{}
			}
		}
	}

	updateDocs := func(ids []string, clearSlug bool) error {
		if len(ids) == 0 {
			return nil
		}
		ub := &queryBuilder{}
		sets := []string{
			"user_id = " + ub.add(target.userID),
			"workspace_id = " + ub.add(nullableStringArg(workspaceStringArg(target.workspaceID))),
			"client_id = NULL",
		}
		if target.workspaceID != "" && target.visibility != "" {
			sets = append(sets, "visibility = "+ub.add(target.visibility))
		}
		if clearSlug {
			sets = append(sets, "slug = NULL")
		}
		return execMapped(ctx, tx, op,
			"UPDATE documents SET "+strings.Join(sets, ", ")+
				" WHERE "+addInClause(ub, "id", ids), ub.args...)
	}
	cleanDocIDs := make([]string, 0, len(dedicatedDocIDs))
	conflictDocIDs := make([]string, 0, len(conflictedDocIDs))
	for _, docID := range dedicatedDocIDs {
		if _, conflicted := conflictedDocIDs[docID]; conflicted {
			conflictDocIDs = append(conflictDocIDs, docID)
		} else {
			cleanDocIDs = append(cleanDocIDs, docID)
		}
	}
	if err := updateDocs(cleanDocIDs, false); err != nil {
		return nil, err
	}
	if err := updateDocs(conflictDocIDs, true); err != nil {
		return nil, err
	}

	hb := &queryBuilder{}
	if target.workspaceID != "" {
		if err := execMapped(ctx, tx, op, `
			UPDATE document_histories SET workspace_id = `+hb.add(target.workspaceID)+`
			WHERE `+addInClause(hb, "document_id", dedicatedDocIDs), hb.args...); err != nil {
			return nil, err
		}
	} else {
		if err := execMapped(ctx, tx, op, `
			UPDATE document_histories SET user_id = `+hb.add(target.userID)+`, workspace_id = NULL
			WHERE `+addInClause(hb, "document_id", dedicatedDocIDs), hb.args...); err != nil {
			return nil, err
		}
	}
	return dedicatedDocIDs, nil
}

func dropSplitDocumentTrees(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	movable map[string]struct{},
) error {
	for len(movable) > 0 {
		ids := make([]string, 0, len(movable))
		for id := range movable {
			ids = append(ids, id)
		}
		blocked := make(map[string]struct{})

		mb := &queryBuilder{}
		movingRows, err := tx.QueryContext(ctx, `
			SELECT id, parent_id FROM documents WHERE `+addInClause(mb, "id", ids), mb.args...)
		if err != nil {
			return mapDBError(op, ctx, err)
		}
		for movingRows.Next() {
			var id string
			var parentID sql.NullString
			if scanErr := movingRows.Scan(&id, &parentID); scanErr != nil {
				_ = movingRows.Close()
				return mapDBError(op, ctx, scanErr)
			}
			if parentID.Valid {
				if _, parentMoves := movable[parentID.String]; !parentMoves {
					blocked[id] = struct{}{}
				}
			}
		}
		if err := movingRows.Err(); err != nil {
			_ = movingRows.Close()
			return mapDBError(op, ctx, err)
		}
		_ = movingRows.Close()

		cb := &queryBuilder{}
		childRows, err := tx.QueryContext(ctx, `
			SELECT id, parent_id FROM documents WHERE `+addInClause(cb, "parent_id", ids), cb.args...)
		if err != nil {
			return mapDBError(op, ctx, err)
		}
		for childRows.Next() {
			var id string
			var parentID sql.NullString
			if scanErr := childRows.Scan(&id, &parentID); scanErr != nil {
				_ = childRows.Close()
				return mapDBError(op, ctx, scanErr)
			}
			if _, childMoves := movable[id]; !childMoves && parentID.Valid {
				blocked[parentID.String] = struct{}{}
			}
		}
		if err := childRows.Err(); err != nil {
			_ = childRows.Close()
			return mapDBError(op, ctx, err)
		}
		_ = childRows.Close()

		if len(blocked) == 0 {
			return nil
		}
		for id := range blocked {
			delete(movable, id)
		}
	}
	return nil
}

// splitTransferJunctionRows moves junction rows whose document moved and
// detaches the rest so neither scope keeps an unresolvable link.
func splitTransferJunctionRows(
	ctx context.Context,
	tx *sql.Tx,
	op, table, parentColumn string,
	parentIDs []string,
	movedDocumentIDs []string,
	target transferTarget,
	withVisibility bool,
) error {
	if len(parentIDs) == 0 {
		return nil
	}
	if len(movedDocumentIDs) > 0 {
		ub := &queryBuilder{}
		sets := []string{
			"user_id = " + ub.add(target.userID),
			"workspace_id = " + ub.add(nullableStringArg(workspaceStringArg(target.workspaceID))),
		}
		if withVisibility && target.workspaceID != "" && target.visibility != "" {
			sets = append(sets, "visibility = "+ub.add(target.visibility))
		}
		if err := execMapped(ctx, tx, op, `
			UPDATE `+table+` SET `+strings.Join(sets, ", ")+`
			WHERE `+addInClause(ub, parentColumn, parentIDs)+`
			  AND `+addInClause(ub, "document_id", movedDocumentIDs), ub.args...); err != nil {
			return err
		}
	}
	db := &queryBuilder{}
	where := addInClause(db, parentColumn, parentIDs)
	if len(movedDocumentIDs) > 0 {
		where += " AND " + notInCondition(db, "document_id", movedDocumentIDs)
	}
	return execMapped(ctx, tx, op, "DELETE FROM "+table+" WHERE "+where, db.args...)
}

// rehomeAgentSpacesForTransferTx moves an agent's dedicated knowledge space
// with it and detaches documents that stayed behind.
func (s *AgentStore) rehomeAgentSpacesForTransferTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	movedDocumentIDs []string,
	target transferTarget,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	ub := &queryBuilder{}
	sets := []string{
		"client_id = NULL",
		"user_id = " + ub.add(target.userID),
		"workspace_id = " + ub.add(nullableStringArg(workspaceStringArg(target.workspaceID))),
	}
	if target.workspaceID != "" && target.visibility != "" {
		sets = append(sets, "visibility = "+ub.add(target.visibility))
	}
	spaceIDs, err := queryStringColumn(ctx, tx, op, `
		UPDATE knowledge_bases SET `+strings.Join(sets, ", ")+`
		WHERE type = 'agent'
		  AND settings -> 'owner' ->> 'id' IN (`+placeholdersFor(ub, agentIDs)+`)
		RETURNING id`, ub.args...)
	if err != nil {
		return err
	}
	if len(spaceIDs) == 0 {
		return nil
	}
	db := &queryBuilder{}
	cond := addInClause(db, "knowledge_base_id", spaceIDs)
	if len(movedDocumentIDs) > 0 {
		cond += " AND " + notInCondition(db, "id", movedDocumentIDs)
	}
	return execMapped(ctx, tx, op, `
		UPDATE documents SET knowledge_base_id = NULL WHERE `+cond, db.args...)
}

// rehomeAgentExpertiseForTransferTx follows the baseline cross-scope policy:
// bindings move with the agent; domains exclusively carried by the moving
// agents (and not shared with a project/workspace/user carrier) follow with
// their insights and runs.
func (s *AgentStore) rehomeAgentExpertiseForTransferTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	target transferTarget,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	cb := &queryBuilder{}
	candidateDomainIDs, err := queryStringColumn(ctx, tx, op, `
		SELECT DISTINCT d.id
		FROM expertise_bindings eb
		INNER JOIN expertise_domains d ON d.id = eb.domain_id
		WHERE `+addInClause(cb, "eb.agent_id", agentIDs)+`
		  AND `+workspaceVisibilitySQL(cb, "d", s.userID, s.workspaceID, false), cb.args...)
	if err != nil {
		return err
	}

	ub := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE expertise_bindings SET workspace_id = `+
		ub.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
		WHERE `+addInClause(ub, "agent_id", agentIDs), ub.args...); err != nil {
		return err
	}
	if len(candidateDomainIDs) == 0 {
		return nil
	}

	moving := stringKeySet(agentIDs)
	bb := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT domain_id, agent_id, project_id, bound_workspace_id, bound_user_id
		FROM expertise_bindings
		WHERE `+addInClause(bb, "domain_id", candidateDomainIDs), bb.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	transferable := make(map[string]struct{}, len(candidateDomainIDs))
	for _, domainID := range candidateDomainIDs {
		transferable[domainID] = struct{}{}
	}
	for rows.Next() {
		var domainID string
		var agentID, projectID, boundWorkspaceID, boundUserID sql.NullString
		if scanErr := rows.Scan(&domainID, &agentID, &projectID, &boundWorkspaceID, &boundUserID); scanErr != nil {
			_ = rows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		_, moves := moving[agentID.String]
		if !agentID.Valid || !moves || projectID.Valid || boundWorkspaceID.Valid || boundUserID.Valid {
			delete(transferable, domainID)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return mapDBError(op, ctx, err)
	}
	_ = rows.Close()
	if len(transferable) == 0 {
		return nil
	}
	ids := make([]string, 0, len(transferable))
	for id := range transferable {
		ids = append(ids, id)
	}
	domainUpdates := []struct {
		table  string
		column string
	}{
		{"expertise_domains", "id"},
		{"expertise_insights", "domain_id"},
		{"expertise_runs", "domain_id"},
	}
	for _, item := range domainUpdates {
		b := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE `+item.table+` SET user_id = `+b.add(target.userID)+`,
				workspace_id = `+b.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
			WHERE `+addInClause(b, item.column, ids), b.args...); err != nil {
			return err
		}
	}
	return nil
}

// rehomeAgentConnectorsForTransferTx implements the baseline
// rehomeAgentConnectorsForScopeTransfer policy: foreign-owned agent-scoped
// connectors are stripped to disconnected reauthorization shells, then every
// ordinary agent-scoped connector and its synced tool rows move to the target
// scope; mounted base rows of other scopes are unmounted.
func (s *AgentStore) rehomeAgentConnectorsForTransferTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	target transferTarget,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	if err := stripForeignAgentConnectorCredentials(
		ctx, tx, op, agentIDs, target.userID, true,
	); err != nil {
		return err
	}

	ub := &queryBuilder{}
	connectorIDs, err := queryStringColumn(ctx, tx, op, `
		UPDATE user_connectors
		SET user_id = `+ub.add(target.userID)+`,
			workspace_id = `+ub.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
		WHERE `+addInClause(ub, "agent_id", agentIDs)+`
		  AND COALESCE(metadata ->> 'agentEval', '') = ''
		RETURNING id::text`, ub.args...)
	if err != nil {
		return err
	}
	if len(connectorIDs) > 0 {
		tb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE user_connector_tools
			SET user_id = `+tb.add(target.userID)+`,
				workspace_id = `+tb.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
			WHERE `+addInClause(tb, "user_connector_id::text", connectorIDs), tb.args...); err != nil {
			return err
		}
	}

	mb := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE user_connectors
		SET metadata = metadata - 'mountedByAgentId'
		WHERE metadata ->> 'mountedByAgentId' IN (`+placeholdersFor(mb, agentIDs)+`)
		  AND COALESCE(metadata ->> 'agentEval', '') = ''`, mb.args...)
}

// stripForeignAgentConnectorCredentials mirrors
// rehomeAgentConnectorsForRecipient: rows owned by a member other than the
// recipient lose their credentials and Composio account bindings. When
// unmountForeign is true it also unmounts other members' mounted base rows.
func stripForeignAgentConnectorCredentials(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	recipientID string,
	unmountForeign bool,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	ub := &queryBuilder{}
	foreignIDs, err := queryStringColumn(ctx, tx, op, `
		UPDATE user_connectors
		SET credentials = NULL,
			is_enabled = false,
			status = 'disconnected',
			token_expires_at = NULL,
			metadata = CASE
				WHEN jsonb_typeof(metadata -> 'composio') = 'object' THEN
					jsonb_set(
						metadata,
						'{composio}',
						((metadata -> 'composio') - 'connectedAccountId' - 'linkedByUserId' - 'redirectUrl')
							|| '{"status":"PENDING"}'::jsonb
					)
				ELSE metadata
			END,
			user_id = `+ub.add(recipientID)+`
		WHERE `+addInClause(ub, "agent_id", agentIDs)+`
		  AND user_id <> `+ub.add(recipientID)+`
		  AND COALESCE(metadata ->> 'agentEval', '') = ''
		RETURNING id::text`, ub.args...)
	if err != nil {
		return err
	}
	if len(foreignIDs) > 0 {
		tb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE user_connector_tools
			SET user_id = `+tb.add(recipientID)+`
			WHERE `+addInClause(tb, "user_connector_id::text", foreignIDs), tb.args...); err != nil {
			return err
		}
	}
	if !unmountForeign {
		return nil
	}
	mb := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE user_connectors
		SET metadata = metadata - 'mountedByAgentId'
		WHERE metadata ->> 'mountedByAgentId' IN (`+placeholdersFor(mb, agentIDs)+`)
		  AND user_id <> `+mb.add(recipientID)+`
		  AND COALESCE(metadata ->> 'agentEval', '') = ''`, mb.args...)
}

// rehomeAgentQuotaForTransferTx moves the moving agents' quota account
// bindings to the target scope and follows exclusive provider accounts owned
// by the destination user.
func (s *AgentStore) rehomeAgentQuotaForTransferTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	target transferTarget,
) error {
	if len(agentIDs) == 0 {
		return nil
	}
	b := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE agent_account_bindings
		SET user_id = `+b.add(target.userID)+`,
			workspace_id = `+b.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
		WHERE `+addInClause(b, "agent_id", agentIDs), b.args...); err != nil {
		return err
	}
	ab := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE agent_provider_accounts a
		SET workspace_id = `+ab.add(nullableStringArg(workspaceStringArg(target.workspaceID)))+`
		WHERE a.user_id = `+ab.add(target.userID)+`
		  AND a.id IN (
			SELECT account_id FROM agent_account_bindings
			WHERE `+addInClause(ab, "agent_id", agentIDs)+`
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM agent_account_bindings b
			WHERE b.account_id = a.id AND `+notInCondition(ab, "b.agent_id", agentIDs)+`
		  )`, ab.args...)
}

// rehomeAgentHandoverTx applies the baseline transferAgentOwnership cross-domain
// policy inside the caller's transaction: quota bindings and exclusive
// accounts, label assignments and exclusive labels, the dedicated space,
// accessible knowledge/file mounts, connectors, expertise and documents.
func (s *AgentStore) rehomeAgentHandoverTx(
	ctx context.Context,
	tx *sql.Tx,
	op, agentID, fromUserID, toUserID string,
) error {
	agentIDs := []string{agentID}
	if err := rehomeQuotaBindingsForRecipientTx(ctx, tx, op, agentIDs, fromUserID, toUserID); err != nil {
		return err
	}
	if err := rehomeLabelsForRecipientTx(ctx, tx, op, agentIDs, fromUserID, toUserID); err != nil {
		return err
	}
	if err := rehomeSpacesForRecipientTx(ctx, tx, op, agentIDs, fromUserID, toUserID); err != nil {
		return err
	}
	if err := detachInaccessibleKnowledgeMountsTx(
		ctx, tx, op, agentIDs, toUserID, s.workspaceID,
	); err != nil {
		return err
	}
	if err := rehomeRetainedKnowledgeMountsTx(
		ctx, tx, op, agentIDs, fromUserID, toUserID, s.workspaceID,
	); err != nil {
		return err
	}
	if err := stripForeignAgentConnectorCredentials(
		ctx, tx, op, agentIDs, toUserID, true,
	); err != nil {
		return err
	}
	if err := rehomeExpertiseForRecipientTx(
		ctx, tx, op, agentIDs, toUserID, s.workspaceID,
	); err != nil {
		return err
	}
	return rehomeDocumentsForRecipientTx(
		ctx, tx, op, agentIDs, fromUserID, toUserID, s.workspaceID,
	)
}

func rehomeQuotaBindingsForRecipientTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	fromUserID, toUserID string,
) error {
	b := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE agent_account_bindings
		SET user_id = `+b.add(toUserID)+`
		WHERE `+addInClause(b, "agent_id", agentIDs)+`
		  AND user_id = `+b.add(fromUserID), b.args...); err != nil {
		return err
	}
	ab := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE agent_provider_accounts a
		SET user_id = `+ab.add(toUserID)+`
		WHERE a.user_id = `+ab.add(fromUserID)+`
		  AND a.id IN (
			SELECT account_id FROM agent_account_bindings
			WHERE `+addInClause(ab, "agent_id", agentIDs)+`
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM agent_account_bindings b
			WHERE b.account_id = a.id AND `+notInCondition(ab, "b.agent_id", agentIDs)+`
		  )`, ab.args...)
}

func rehomeLabelsForRecipientTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	fromUserID, toUserID string,
) error {
	b := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE agent_label_assignments
		SET user_id = `+b.add(toUserID)+`
		WHERE `+addInClause(b, "agent_id", agentIDs)+`
		  AND user_id = `+b.add(fromUserID), b.args...); err != nil {
		return err
	}
	lb := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE agent_labels l
		SET user_id = `+lb.add(toUserID)+`
		WHERE l.user_id = `+lb.add(fromUserID)+`
		  AND l.id IN (
			SELECT label_id FROM agent_label_assignments
			WHERE `+addInClause(lb, "agent_id", agentIDs)+`
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM agent_label_assignments a
			WHERE a.label_id = l.id AND `+notInCondition(lb, "a.agent_id", agentIDs)+`
		  )`, lb.args...)
}

func rehomeSpacesForRecipientTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	fromUserID, toUserID string,
) error {
	b := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE knowledge_bases
		SET user_id = `+b.add(toUserID)+`, client_id = NULL
		WHERE type = 'agent'
		  AND settings -> 'owner' ->> 'id' IN (`+placeholdersFor(b, agentIDs)+`)
		  AND user_id = `+b.add(fromUserID), b.args...)
}

// detachInaccessibleKnowledgeMountsTx removes knowledge-base and file mounts
// the recipient cannot read in the workspace (baseline
// detachAgentKnowledgeMountsForRecipient).
func detachInaccessibleKnowledgeMountsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	recipientID, workspaceID string,
) error {
	if len(agentIDs) == 0 || workspaceID == "" {
		return nil
	}
	kb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM agents_knowledge_bases a
		WHERE `+addInClause(kb, "a.agent_id", agentIDs)+`
		  AND a.workspace_id = `+kb.add(workspaceID)+`
		  AND NOT EXISTS (
			SELECT 1 FROM knowledge_bases k
			WHERE k.id = a.knowledge_base_id
			  AND k.workspace_id = `+kb.add(workspaceID)+`
			  AND (k.visibility IS NULL OR k.visibility = 'public'
			       OR (k.visibility IN ('private', 'owner') AND k.user_id = `+kb.add(recipientID)+`))
			  AND k.is_deleted IS NOT TRUE
		  )`, kb.args...); err != nil {
		return err
	}
	fb := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		DELETE FROM agents_files a
		WHERE `+addInClause(fb, "a.agent_id", agentIDs)+`
		  AND a.workspace_id = `+fb.add(workspaceID)+`
		  AND NOT EXISTS (
			SELECT 1 FROM files f
			WHERE f.id = a.file_id
			  AND f.workspace_id = `+fb.add(workspaceID)+`
			  AND (f.visibility IS NULL OR f.visibility = 'public'
			       OR (f.visibility IN ('private', 'owner') AND f.user_id = `+fb.add(recipientID)+`))
			  AND f.is_deleted IS NOT TRUE
		  )`, fb.args...)
}

// rehomeRetainedKnowledgeMountsTx re-homes mount rows the previous owner
// created after inaccessible ones have been detached. File mounts merge away
// duplicates the recipient already holds.
func rehomeRetainedKnowledgeMountsTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	fromUserID, recipientID, workspaceID string,
) error {
	if len(agentIDs) == 0 || workspaceID == "" {
		return nil
	}
	kb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE agents_knowledge_bases
		SET user_id = `+kb.add(recipientID)+`
		WHERE `+addInClause(kb, "agent_id", agentIDs)+`
		  AND user_id = `+kb.add(fromUserID)+`
		  AND workspace_id = `+kb.add(workspaceID), kb.args...); err != nil {
		return err
	}
	fb := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		DELETE FROM agents_files a
		WHERE `+addInClause(fb, "a.agent_id", agentIDs)+`
		  AND a.user_id = `+fb.add(fromUserID)+`
		  AND EXISTS (
			SELECT 1 FROM agents_files r
			WHERE r.agent_id = a.agent_id
			  AND r.file_id = a.file_id
			  AND r.user_id = `+fb.add(recipientID)+`
		  )`, fb.args...); err != nil {
		return err
	}
	ub := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE agents_files
		SET user_id = `+ub.add(recipientID)+`
		WHERE `+addInClause(ub, "agent_id", agentIDs)+`
		  AND user_id = `+ub.add(fromUserID)+`
		  AND workspace_id = `+ub.add(workspaceID), ub.args...)
}

// rehomeExpertiseForRecipientTx re-homes agent-exclusive domains the recipient
// could not otherwise see and unbinds shared ones (baseline
// rehomeAgentExpertiseForRecipient).
func rehomeExpertiseForRecipientTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	recipientID, workspaceID string,
) error {
	if len(agentIDs) == 0 || workspaceID == "" {
		return nil
	}
	db := &queryBuilder{}
	domainIDs, err := queryStringColumn(ctx, tx, op, `
		SELECT DISTINCT eb.domain_id
		FROM expertise_bindings eb
		INNER JOIN expertise_domains d ON d.id = eb.domain_id
		WHERE `+addInClause(db, "eb.agent_id", agentIDs)+`
		  AND NOT (
			d.workspace_id = `+db.add(workspaceID)+`
			AND (d.visibility IS NULL OR d.visibility = 'public'
			     OR (d.visibility IN ('private', 'owner') AND d.user_id = `+db.add(recipientID)+`))
		  )`, db.args...)
	if err != nil {
		return err
	}
	for _, domainID := range domainIDs {
		ob := &queryBuilder{}
		outside, countErr := rowExists(ctx, tx, op, `
			SELECT 1 FROM expertise_bindings
			WHERE domain_id = `+ob.add(domainID)+`
			  AND (agent_id IS NULL OR `+notInCondition(ob, "agent_id", agentIDs)+`)
			LIMIT 1`, ob.args...)
		if countErr != nil {
			return countErr
		}
		if !outside {
			ub := &queryBuilder{}
			if err := execMapped(ctx, tx, op, `
				UPDATE expertise_domains SET user_id = `+ub.add(recipientID)+`
				WHERE id = `+ub.add(domainID), ub.args...); err != nil {
				return err
			}
			continue
		}
		delb := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM expertise_bindings
			WHERE domain_id = `+delb.add(domainID)+`
			  AND `+addInClause(delb, "agent_id", agentIDs), delb.args...); err != nil {
			return err
		}
	}
	return nil
}

// rehomeDocumentsForRecipientTx implements the baseline
// rehomeAgentDocumentsForRecipient policy: dedicated documents re-home with
// the agent, associated documents stay with their owner, inaccessible
// bindings detach, and duplicate bindings merge to the recipient's row.
func rehomeDocumentsForRecipientTx(
	ctx context.Context,
	tx *sql.Tx,
	op string,
	agentIDs []string,
	fromUserID, recipientID, workspaceID string,
) error {
	if len(agentIDs) == 0 || workspaceID == "" {
		return nil
	}
	type bindingRow struct {
		agentID        string
		bindingID      string
		templateID     sql.NullString
		documentID     string
		documentUserID string
		source         string
		sourceType     string
		accessible     bool
	}
	rb := &queryBuilder{}
	rows, err := tx.QueryContext(ctx, `
		SELECT ad.agent_id, ad.id::text, ad.template_id, ad.document_id,
		       d.user_id, d.source, d.source_type,
		       COALESCE((d.workspace_id = `+rb.add(workspaceID)+`
		        AND (d.visibility IS NULL OR d.visibility = 'public'
		             OR (d.visibility IN ('private', 'owner') AND d.user_id = `+rb.add(recipientID)+`))), false)
		       AND d.is_deleted IS NOT TRUE
		FROM agent_documents ad
		INNER JOIN documents d ON d.id = ad.document_id
		WHERE `+addInClause(rb, "ad.agent_id", agentIDs)+`
		  AND ad.user_id = `+rb.add(fromUserID)+`
		ORDER BY ad.agent_id, ad.document_id, ad.id`, rb.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	bindings := make([]bindingRow, 0)
	for rows.Next() {
		var row bindingRow
		var templateID sql.NullString
		if scanErr := rows.Scan(
			&row.agentID, &row.bindingID, &templateID, &row.documentID,
			&row.documentUserID, &row.source, &row.sourceType, &row.accessible,
		); scanErr != nil {
			_ = rows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		row.templateID = templateID
		bindings = append(bindings, row)
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return mapDBError(op, ctx, iterErr)
	}
	_ = rows.Close()
	if len(bindings) == 0 {
		return nil
	}

	dedicatedCandidates := make([]bindingRow, 0)
	for _, row := range bindings {
		if row.documentUserID == fromUserID &&
			isDedicatedAgentDocumentProvenance(row.source, row.sourceType) {
			dedicatedCandidates = append(dedicatedCandidates, row)
		}
	}
	externallyBound := make(map[string]struct{})
	if len(dedicatedCandidates) > 0 {
		candidateDocIDs := uniqueStrings(func() []string {
			out := make([]string, 0, len(dedicatedCandidates))
			for _, row := range dedicatedCandidates {
				out = append(out, row.documentID)
			}
			return out
		}())
		ab := &queryBuilder{}
		otherBindings, queryErr := queryStringColumn(ctx, tx, op, `
			SELECT DISTINCT document_id FROM agent_documents
			WHERE `+addInClause(ab, "document_id", candidateDocIDs)+`
			  AND `+notInCondition(ab, "agent_id", agentIDs), ab.args...)
		if queryErr != nil {
			return queryErr
		}
		for _, id := range otherBindings {
			externallyBound[id] = struct{}{}
		}
		tb := &queryBuilder{}
		topicDocs, queryErr := queryStringColumn(ctx, tx, op, `
			SELECT DISTINCT document_id FROM topic_documents
			WHERE `+addInClause(tb, "document_id", candidateDocIDs), tb.args...)
		if queryErr != nil {
			return queryErr
		}
		for _, id := range topicDocs {
			externallyBound[id] = struct{}{}
		}
		tb = &queryBuilder{}
		taskDocs, queryErr := queryStringColumn(ctx, tx, op, `
			SELECT DISTINCT document_id FROM task_documents
			WHERE `+addInClause(tb, "document_id", candidateDocIDs), tb.args...)
		if queryErr != nil {
			return queryErr
		}
		for _, id := range taskDocs {
			externallyBound[id] = struct{}{}
		}
	}

	dedicatedIDs := make(map[string]struct{})
	dedicated := make([]bindingRow, 0)
	for _, row := range dedicatedCandidates {
		if _, bound := externallyBound[row.documentID]; bound {
			continue
		}
		dedicated = append(dedicated, row)
		dedicatedIDs[row.bindingID] = struct{}{}
	}
	associated := make([]bindingRow, 0)
	for _, row := range bindings {
		if _, isDedicated := dedicatedIDs[row.bindingID]; !isDedicated {
			associated = append(associated, row)
		}
	}
	detached := make([]bindingRow, 0)
	retained := make([]bindingRow, 0)
	for _, row := range associated {
		if !row.accessible {
			detached = append(detached, row)
			continue
		}
		retained = append(retained, row)
	}

	recipientPairs := make(map[string]struct{})
	pb := &queryBuilder{}
	pairRows, err := tx.QueryContext(ctx, `
		SELECT agent_id, document_id FROM agent_documents
		WHERE `+addInClause(pb, "agent_id", agentIDs)+`
		  AND user_id = `+pb.add(recipientID), pb.args...)
	if err != nil {
		return mapDBError(op, ctx, err)
	}
	for pairRows.Next() {
		var agentID, documentID string
		if scanErr := pairRows.Scan(&agentID, &documentID); scanErr != nil {
			_ = pairRows.Close()
			return mapDBError(op, ctx, scanErr)
		}
		recipientPairs[agentID+":"+documentID] = struct{}{}
	}
	if err := pairRows.Err(); err != nil {
		_ = pairRows.Close()
		return mapDBError(op, ctx, err)
	}
	_ = pairRows.Close()
	isDuplicate := func(row bindingRow) bool {
		_, ok := recipientPairs[row.agentID+":"+row.documentID]
		return ok
	}

	deleteIDs := make([]string, 0, len(detached)+len(dedicated))
	rehomeIDs := make([]string, 0, len(dedicated)+len(retained))
	dedicatedDocIDs := make([]string, 0, len(dedicated))
	for _, row := range detached {
		deleteIDs = append(deleteIDs, row.bindingID)
	}
	for _, row := range dedicated {
		dedicatedDocIDs = append(dedicatedDocIDs, row.documentID)
		if isDuplicate(row) {
			deleteIDs = append(deleteIDs, row.bindingID)
			continue
		}
		rehomeIDs = append(rehomeIDs, row.bindingID)
	}
	for _, row := range retained {
		if isDuplicate(row) {
			deleteIDs = append(deleteIDs, row.bindingID)
			continue
		}
		rehomeIDs = append(rehomeIDs, row.bindingID)
	}

	if len(deleteIDs) > 0 {
		db := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			DELETE FROM agent_documents WHERE `+addInClause(db, "id::text", deleteIDs),
			db.args...); err != nil {
			return err
		}
	}
	if len(rehomeIDs) > 0 {
		ub := &queryBuilder{}
		if err := execMapped(ctx, tx, op, `
			UPDATE agent_documents SET user_id = `+ub.add(recipientID)+`
			WHERE `+addInClause(ub, "id::text", rehomeIDs), ub.args...); err != nil {
			return err
		}
	}
	dedicatedDocIDs = uniqueStrings(dedicatedDocIDs)
	if len(dedicatedDocIDs) == 0 {
		return nil
	}
	db := &queryBuilder{}
	if err := execMapped(ctx, tx, op, `
		UPDATE documents
		SET client_id = NULL, user_id = `+db.add(recipientID)+`
		WHERE `+addInClause(db, "id", dedicatedDocIDs)+`
		  AND user_id = `+db.add(fromUserID), db.args...); err != nil {
		return err
	}
	hb := &queryBuilder{}
	return execMapped(ctx, tx, op, `
		UPDATE document_histories
		SET user_id = `+hb.add(recipientID)+`
		WHERE `+addInClause(hb, "document_id", dedicatedDocIDs)+`
		  AND user_id = `+hb.add(fromUserID), hb.args...)
}

// workspaceStringArg returns a pointer for the workspace column or nil for
// personal scope.
func workspaceStringArg(workspaceID string) *string {
	if workspaceID == "" {
		return nil
	}
	value := workspaceID
	return &value
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
