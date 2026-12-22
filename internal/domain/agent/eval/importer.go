package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/core"
	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

// Importer parses and persists benchmark/dataset packages. It performs no
// network access: the package is supplied by the caller as local JSON.
type Importer struct {
	stores StoreFactory
	now    func() time.Time
}

// NewImporter creates a benchmark package importer.
func NewImporter(stores StoreFactory, now func() time.Time) *Importer {
	if now == nil {
		now = time.Now
	}
	return &Importer{stores: stores, now: now}
}

// ImportPackage decodes and persists one package. When replace is false an
// existing deterministic ID is left untouched (idempotent re-import); when
// true its mutable fields and cases are updated. Content is validated before
// any write so a malformed package never leaves a half-imported dataset.
func (i *Importer) ImportPackage(
	ctx context.Context,
	scope RunScope,
	raw []byte,
	replace bool,
) (ImportResult, error) {
	if i == nil || i.stores == nil {
		return ImportResult{}, errors.New("eval: importer store factory is not configured")
	}
	if strings.TrimSpace(scope.UserID) == "" {
		return ImportResult{}, errors.New("eval: import user is required")
	}
	var pkg BenchmarkPackage
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return ImportResult{}, fmt.Errorf("eval: decode benchmark package: %w", err)
	}
	if err := validatePackage(&pkg); err != nil {
		return ImportResult{}, err
	}
	evalStore := i.stores(scope)
	result := ImportResult{Replaced: replace}
	scopeSeed := strings.TrimSpace(scope.UserID) + "|" + strings.TrimSpace(scope.WorkspaceID)

	benchmarkID := ""
	if pkg.Benchmark != nil {
		id, err := i.upsertBenchmark(ctx, evalStore, scopeSeed, pkg.Benchmark, replace)
		if err != nil {
			return ImportResult{}, err
		}
		benchmarkID = id
		result.BenchmarkID = id
	}

	environmentIDs := map[string]string{}
	for _, environment := range pkg.Environments {
		id, err := i.upsertEnvironment(ctx, evalStore, scopeSeed, environment, replace)
		if err != nil {
			return ImportResult{}, err
		}
		environmentIDs[environment.Identifier] = id
		environmentIDs[id] = id
		result.EnvironmentIDs = append(result.EnvironmentIDs, id)
	}

	datasetID, err := i.upsertDataset(ctx, evalStore, scopeSeed, pkg.Dataset, benchmarkID, replace)
	if err != nil {
		return ImportResult{}, err
	}
	result.DatasetID = datasetID

	for index, item := range pkg.Cases {
		caseID := packageCaseID(datasetID, item, index)
		sortOrder := index + 1
		if item.SortOrder != nil {
			sortOrder = *item.SortOrder
		}
		var environmentID *string
		if rawEnv := strings.TrimSpace(item.EnvironmentID); rawEnv != "" {
			resolved, exists := environmentIDs[rawEnv]
			if !exists {
				return ImportResult{}, fmt.Errorf(
					"eval: case %d references unknown environment %q", index, rawEnv,
				)
			}
			environmentID = &resolved
		}
		metadata := cloneMap(item.Metadata)
		if caseKey := strings.TrimSpace(item.CaseID); caseKey != "" {
			if _, exists := metadata["caseId"]; !exists {
				metadata["caseId"] = caseKey
			}
		}
		var evalMode *string
		if mode := strings.TrimSpace(item.EvalMode); mode != "" {
			evalMode = &mode
		}
		_, err := evalStore.GetTestCase(ctx, caseID)
		switch {
		case err == nil:
			if !replace {
				result.SkippedCases++
				continue
			}
			input := store.UpdateAgentEvalTestCaseInput{
				Content:       item.Content,
				SortOrder:     store.SetOptional(&sortOrder),
				EvalConfig:    store.SetOptional(item.EvalConfig),
				Metadata:      store.SetOptional(metadata),
				EnvironmentID: store.SetOptional(environmentID),
			}
			if evalMode != nil {
				input.EvalMode = store.SetOptional(evalMode)
			} else {
				input.EvalMode = store.ClearOptional[*string]()
			}
			if _, updateErr := evalStore.UpdateTestCase(ctx, caseID, input); updateErr != nil {
				return ImportResult{}, classifyStoreError("update test case", updateErr)
			}
			result.UpdatedCases++
		case errors.Is(err, store.ErrNotFound):
			input := store.CreateAgentEvalTestCaseInput{
				ID:            caseID,
				DatasetID:     datasetID,
				EnvironmentID: environmentID,
				Content:       item.Content,
				EvalMode:      evalMode,
				EvalConfig:    item.EvalConfig,
				Metadata:      metadata,
				SortOrder:     &sortOrder,
			}
			if _, createErr := evalStore.CreateTestCase(ctx, input); createErr != nil {
				return ImportResult{}, classifyStoreError("create test case", createErr)
			}
			result.CreatedCases++
		default:
			return ImportResult{}, classifyStoreError("load test case", err)
		}
	}
	return result, nil
}

func validatePackage(pkg *BenchmarkPackage) error {
	if pkg.SchemaVersion != 0 && pkg.SchemaVersion != 1 {
		return fmt.Errorf("eval: unsupported package schemaVersion %d", pkg.SchemaVersion)
	}
	if pkg.Benchmark != nil {
		if strings.TrimSpace(pkg.Benchmark.Identifier) == "" {
			return errors.New("eval: benchmark identifier is required")
		}
		if strings.TrimSpace(pkg.Benchmark.Name) == "" {
			return errors.New("eval: benchmark name is required")
		}
	}
	if strings.TrimSpace(pkg.Dataset.Identifier) == "" {
		return errors.New("eval: dataset identifier is required")
	}
	if strings.TrimSpace(pkg.Dataset.Name) == "" {
		return errors.New("eval: dataset name is required")
	}
	if strings.TrimSpace(pkg.Dataset.EvalMode) != "" &&
		!core.IsEvalMode(strings.TrimSpace(pkg.Dataset.EvalMode)) {
		return fmt.Errorf("eval: unsupported dataset evalMode %q", pkg.Dataset.EvalMode)
	}
	if len(pkg.Cases) == 0 {
		return errors.New("eval: package must contain at least one test case")
	}
	seenCaseKeys := map[string]struct{}{}
	environmentKeys := map[string]struct{}{}
	for index, environment := range pkg.Environments {
		key := strings.TrimSpace(environment.Identifier)
		if key == "" {
			key = strings.TrimSpace(environment.ID)
		}
		if key != "" {
			if _, duplicate := environmentKeys[key]; duplicate {
				return fmt.Errorf("eval: duplicate environment %q", key)
			}
			environmentKeys[key] = struct{}{}
		}
		if strings.TrimSpace(environment.Name) == "" {
			return fmt.Errorf("eval: environment %d name is required", index)
		}
	}
	for index, item := range pkg.Cases {
		if item.Content == nil {
			return fmt.Errorf("eval: case %d content is required", index)
		}
		if input, _ := item.Content["input"].(string); strings.TrimSpace(input) == "" {
			return fmt.Errorf("eval: case %d input is required", index)
		}
		if mode := strings.TrimSpace(item.EvalMode); mode != "" && !core.IsEvalMode(mode) {
			return fmt.Errorf("eval: case %d unsupported evalMode %q", index, mode)
		}
		key := strings.TrimSpace(item.CaseID)
		if key == "" {
			key = strings.TrimSpace(stringFromMap(item.Metadata, "caseId", ""))
		}
		if key != "" {
			if _, duplicate := seenCaseKeys[key]; duplicate {
				return fmt.Errorf("eval: duplicate caseId %q", key)
			}
			seenCaseKeys[key] = struct{}{}
		}
	}
	return nil
}

func (i *Importer) upsertBenchmark(
	ctx context.Context,
	evalStore Store,
	scopeSeed string,
	item *BenchmarkPackageItem,
	replace bool,
) (string, error) {
	id := strings.TrimSpace(item.ID)
	if id == "" {
		id = stableEvalID("evb_", scopeSeed+"|"+item.Identifier)
	}
	_, err := evalStore.GetBenchmark(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		input := store.CreateAgentEvalBenchmarkInput{
			ID:         id,
			Identifier: strings.TrimSpace(item.Identifier),
			Name:       strings.TrimSpace(item.Name),
			Rubrics:    item.Rubrics,
			Metadata:   cloneMap(item.Metadata),
		}
		if item.Description != "" {
			description := strings.TrimSpace(item.Description)
			input.Description = &description
		}
		if item.ReferenceURL != "" {
			reference := strings.TrimSpace(item.ReferenceURL)
			input.ReferenceURL = &reference
		}
		if _, createErr := evalStore.CreateBenchmark(ctx, input); createErr != nil {
			return "", classifyStoreError("create benchmark", createErr)
		}
		return id, nil
	}
	if err != nil {
		return "", classifyStoreError("load benchmark", err)
	}
	if !replace {
		return id, nil
	}
	name := strings.TrimSpace(item.Name)
	input := store.UpdateAgentEvalBenchmarkInput{
		Name:     &name,
		Rubrics:  item.Rubrics,
		Metadata: store.SetOptional(cloneMap(item.Metadata)),
	}
	if item.Description != "" {
		description := strings.TrimSpace(item.Description)
		input.Description = store.SetOptional(&description)
	} else {
		input.Description = store.ClearOptional[*string]()
	}
	if item.ReferenceURL != "" {
		reference := strings.TrimSpace(item.ReferenceURL)
		input.ReferenceURL = store.SetOptional(&reference)
	} else {
		input.ReferenceURL = store.ClearOptional[*string]()
	}
	if _, updateErr := evalStore.UpdateBenchmark(ctx, id, input); updateErr != nil {
		return "", classifyStoreError("update benchmark", updateErr)
	}
	return id, nil
}

func (i *Importer) upsertEnvironment(
	ctx context.Context,
	evalStore Store,
	scopeSeed string,
	item EnvironmentPackage,
	replace bool,
) (string, error) {
	id := strings.TrimSpace(item.ID)
	if id == "" {
		key := strings.TrimSpace(item.Identifier)
		if key == "" {
			key = strings.TrimSpace(item.Name)
		}
		id = uuid.NewSHA1(uuid.NameSpaceURL, []byte("lobehub:eval-env:"+scopeSeed+"|"+key)).String()
	}
	var identifier *string
	if key := strings.TrimSpace(item.Identifier); key != "" {
		identifier = &key
	}
	_, err := evalStore.GetEnvironment(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		input := store.CreateAgentEvalEnvironmentInput{
			ID:         id,
			Identifier: identifier,
			Name:       strings.TrimSpace(item.Name),
			Config:     cloneMap(item.Config),
			Metadata:   cloneMap(item.Metadata),
		}
		if item.Description != "" {
			description := strings.TrimSpace(item.Description)
			input.Description = &description
		}
		if _, createErr := evalStore.CreateEnvironment(ctx, input); createErr != nil {
			return "", classifyStoreError("create environment", createErr)
		}
		return id, nil
	}
	if err != nil {
		return "", classifyStoreError("load environment", err)
	}
	if !replace {
		return id, nil
	}
	name := strings.TrimSpace(item.Name)
	input := store.UpdateAgentEvalEnvironmentInput{
		Name:       &name,
		Identifier: store.SetOptional(identifier),
		Config:     cloneMap(item.Config),
		Metadata:   store.SetOptional(cloneMap(item.Metadata)),
	}
	if item.Description != "" {
		description := strings.TrimSpace(item.Description)
		input.Description = store.SetOptional(&description)
	} else {
		input.Description = store.ClearOptional[*string]()
	}
	if _, updateErr := evalStore.UpdateEnvironment(ctx, id, input); updateErr != nil {
		return "", classifyStoreError("update environment", updateErr)
	}
	return id, nil
}

func (i *Importer) upsertDataset(
	ctx context.Context,
	evalStore Store,
	scopeSeed string,
	item BenchmarkPackageDataset,
	benchmarkID string,
	replace bool,
) (string, error) {
	id := strings.TrimSpace(item.ID)
	if id == "" {
		id = stableEvalID("ds_", scopeSeed+"|"+item.Identifier)
	}
	var benchmarkPtr *string
	if benchmarkID != "" {
		benchmarkPtr = &benchmarkID
	}
	var evalMode *string
	if mode := strings.TrimSpace(item.EvalMode); mode != "" {
		evalMode = &mode
	}
	_, err := evalStore.GetDataset(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		input := store.CreateAgentEvalDatasetInput{
			ID:          id,
			BenchmarkID: benchmarkPtr,
			Identifier:  strings.TrimSpace(item.Identifier),
			Name:        strings.TrimSpace(item.Name),
			EvalMode:    evalMode,
			EvalConfig:  cloneMap(item.EvalConfig),
			Metadata:    cloneMap(item.Metadata),
		}
		if item.Description != "" {
			description := strings.TrimSpace(item.Description)
			input.Description = &description
		}
		if _, createErr := evalStore.CreateDataset(ctx, input); createErr != nil {
			return "", classifyStoreError("create dataset", createErr)
		}
		return id, nil
	}
	if err != nil {
		return "", classifyStoreError("load dataset", err)
	}
	if !replace {
		return id, nil
	}
	name := strings.TrimSpace(item.Name)
	input := store.UpdateAgentEvalDatasetInput{
		Name:       &name,
		EvalConfig: store.SetOptional(cloneMap(item.EvalConfig)),
		Metadata:   store.SetOptional(cloneMap(item.Metadata)),
	}
	if benchmarkPtr != nil {
		input.BenchmarkID = store.SetOptional(benchmarkPtr)
	} else {
		input.BenchmarkID = store.ClearOptional[*string]()
	}
	if evalMode != nil {
		input.EvalMode = store.SetOptional(evalMode)
	} else {
		input.EvalMode = store.ClearOptional[*string]()
	}
	if item.Description != "" {
		description := strings.TrimSpace(item.Description)
		input.Description = store.SetOptional(&description)
	} else {
		input.Description = store.ClearOptional[*string]()
	}
	if _, updateErr := evalStore.UpdateDataset(ctx, id, input); updateErr != nil {
		return "", classifyStoreError("update dataset", updateErr)
	}
	return id, nil
}

func packageCaseID(datasetID string, item BenchmarkPackageCase, index int) string {
	if id := strings.TrimSpace(item.ID); id != "" {
		return id
	}
	key := strings.TrimSpace(item.CaseID)
	if key == "" {
		key = strings.TrimSpace(stringFromMap(item.Metadata, "caseId", ""))
	}
	if key == "" {
		key = fmt.Sprintf("case-%d", index+1)
	}
	return stableEvalID("case_", datasetID+"|"+key)
}

func stableEvalID(prefix, seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return prefix + hex.EncodeToString(sum[:8])
}
