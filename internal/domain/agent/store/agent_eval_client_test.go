package store_test

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/agent/store"
)

type evalStoreClient struct {
	ctx   context.Context
	store *store.AgentEvalStore
}

func (c *evalStoreClient) CreateBenchmark(
	input store.CreateAgentEvalBenchmarkInput,
) (*store.AgentEvalBenchmarkRecord, error) {
	return c.store.CreateBenchmark(c.ctx, input)
}

func (c *evalStoreClient) GetBenchmark(id string) (*store.AgentEvalBenchmarkRecord, error) {
	return c.store.GetBenchmark(c.ctx, id)
}

func (c *evalStoreClient) ListBenchmarks(
	params store.ListAgentEvalBenchmarksParams,
) ([]*store.AgentEvalBenchmarkRecord, int, error) {
	return c.store.ListBenchmarks(c.ctx, params)
}

func (c *evalStoreClient) UpdateBenchmark(
	id string,
	input store.UpdateAgentEvalBenchmarkInput,
) (*store.AgentEvalBenchmarkRecord, error) {
	return c.store.UpdateBenchmark(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteBenchmark(id string) error {
	return c.store.DeleteBenchmark(c.ctx, id)
}

func (c *evalStoreClient) CreateDataset(
	input store.CreateAgentEvalDatasetInput,
) (*store.AgentEvalDatasetRecord, error) {
	return c.store.CreateDataset(c.ctx, input)
}

func (c *evalStoreClient) GetDataset(id string) (*store.AgentEvalDatasetRecord, error) {
	return c.store.GetDataset(c.ctx, id)
}

func (c *evalStoreClient) ListDatasets(
	params store.ListAgentEvalDatasetsParams,
) ([]*store.AgentEvalDatasetRecord, int, error) {
	return c.store.ListDatasets(c.ctx, params)
}

func (c *evalStoreClient) UpdateDataset(
	id string,
	input store.UpdateAgentEvalDatasetInput,
) (*store.AgentEvalDatasetRecord, error) {
	return c.store.UpdateDataset(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteDataset(id string) error {
	return c.store.DeleteDataset(c.ctx, id)
}

func (c *evalStoreClient) CreateEnvironment(
	input store.CreateAgentEvalEnvironmentInput,
) (*store.AgentEvalEnvironmentRecord, error) {
	return c.store.CreateEnvironment(c.ctx, input)
}

func (c *evalStoreClient) ListEnvironments(
	params store.ListAgentEvalEnvironmentsParams,
) ([]*store.AgentEvalEnvironmentRecord, int, error) {
	return c.store.ListEnvironments(c.ctx, params)
}

func (c *evalStoreClient) UpdateEnvironment(
	id string,
	input store.UpdateAgentEvalEnvironmentInput,
) (*store.AgentEvalEnvironmentRecord, error) {
	return c.store.UpdateEnvironment(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteEnvironment(id string) error {
	return c.store.DeleteEnvironment(c.ctx, id)
}

func (c *evalStoreClient) CreateTestCase(
	input store.CreateAgentEvalTestCaseInput,
) (*store.AgentEvalTestCaseRecord, error) {
	return c.store.CreateTestCase(c.ctx, input)
}

func (c *evalStoreClient) BatchCreateTestCases(
	datasetID string,
	inputs []store.CreateAgentEvalTestCaseInput,
) ([]*store.AgentEvalTestCaseRecord, error) {
	return c.store.BatchCreateTestCases(c.ctx, datasetID, inputs)
}

func (c *evalStoreClient) GetTestCase(id string) (*store.AgentEvalTestCaseRecord, error) {
	return c.store.GetTestCase(c.ctx, id)
}

func (c *evalStoreClient) ListTestCases(
	params store.ListAgentEvalTestCasesParams,
) ([]*store.AgentEvalTestCaseRecord, int, error) {
	return c.store.ListTestCases(c.ctx, params)
}

func (c *evalStoreClient) UpdateTestCase(
	id string,
	input store.UpdateAgentEvalTestCaseInput,
) (*store.AgentEvalTestCaseRecord, error) {
	return c.store.UpdateTestCase(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteTestCase(id string) error {
	return c.store.DeleteTestCase(c.ctx, id)
}

func (c *evalStoreClient) CreateExperiment(
	input store.CreateAgentEvalExperimentInput,
) (
	*store.AgentEvalExperimentRecord,
	[]*store.AgentEvalExperimentBenchmarkRecord,
	bool,
	error,
) {
	return c.store.CreateExperiment(c.ctx, input)
}

func (c *evalStoreClient) GetExperiment(
	id string,
) (
	*store.AgentEvalExperimentRecord,
	[]*store.AgentEvalExperimentBenchmarkRecord,
	[]*store.AgentEvalDatasetRecord,
	[]*store.AgentEvalRunRecord,
	error,
) {
	return c.store.GetExperiment(c.ctx, id)
}

func (c *evalStoreClient) ListExperiments(
	params store.ListAgentEvalExperimentsParams,
) ([]*store.AgentEvalExperimentRecord, int, error) {
	return c.store.ListExperiments(c.ctx, params)
}

func (c *evalStoreClient) UpdateExperiment(
	id string,
	input store.UpdateAgentEvalExperimentInput,
) (
	*store.AgentEvalExperimentRecord,
	[]*store.AgentEvalExperimentBenchmarkRecord,
	error,
) {
	return c.store.UpdateExperiment(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteExperiment(id string, deleteRuns bool) error {
	return c.store.DeleteExperiment(c.ctx, id, deleteRuns)
}

func (c *evalStoreClient) AddExperimentBenchmark(
	experimentID, benchmarkID string,
) (*store.AgentEvalExperimentBenchmarkRecord, bool, error) {
	return c.store.AddExperimentBenchmark(c.ctx, experimentID, benchmarkID)
}

func (c *evalStoreClient) RemoveExperimentBenchmark(
	experimentID, benchmarkID string,
) (bool, error) {
	return c.store.RemoveExperimentBenchmark(c.ctx, experimentID, benchmarkID)
}

func (c *evalStoreClient) CreateRun(
	input store.CreateAgentEvalRunInput,
) (*store.AgentEvalRunRecord, bool, error) {
	return c.store.CreateRun(c.ctx, input)
}

func (c *evalStoreClient) GetRun(id string) (*store.AgentEvalRunRecord, error) {
	return c.store.GetRun(c.ctx, id)
}

func (c *evalStoreClient) ListRuns(
	params store.ListAgentEvalRunsParams,
) ([]*store.AgentEvalRunRecord, int, error) {
	return c.store.ListRuns(c.ctx, params)
}

func (c *evalStoreClient) UpdateRun(
	id string,
	input store.UpdateAgentEvalRunInput,
) (*store.AgentEvalRunRecord, error) {
	return c.store.UpdateRun(c.ctx, id, input)
}

func (c *evalStoreClient) UpdateRunStatus(
	id string,
	input store.UpdateAgentEvalRunStatusInput,
) (*store.AgentEvalRunRecord, bool, error) {
	return c.store.UpdateRunStatus(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteRun(id string) error {
	return c.store.DeleteRun(c.ctx, id)
}

func (c *evalStoreClient) GetRunResults(
	id string,
) (*store.AgentEvalRunRecord, []*store.AgentEvalRunTopicRecord, error) {
	return c.store.GetRunResults(c.ctx, id)
}

func (c *evalStoreClient) CreateRunTopic(
	input store.CreateAgentEvalRunTopicInput,
) (*store.AgentEvalRunTopicRecord, error) {
	return c.store.CreateRunTopic(c.ctx, input)
}

func (c *evalStoreClient) ListRunTopics(
	params store.ListAgentEvalRunTopicsParams,
) ([]*store.AgentEvalRunTopicRecord, int, error) {
	return c.store.ListRunTopics(c.ctx, params)
}

func (c *evalStoreClient) UpdateRunTopic(
	runID, topicID string,
	input store.UpdateAgentEvalRunTopicInput,
) (*store.AgentEvalRunTopicRecord, bool, error) {
	return c.store.UpdateRunTopic(c.ctx, runID, topicID, input)
}

func (c *evalStoreClient) CreateMemory(
	input store.CreateAgentEvalMemoryInput,
) (*store.AgentEvalMemoryRecord, error) {
	return c.store.CreateMemory(c.ctx, input)
}

func (c *evalStoreClient) GetMemory(id string) (*store.AgentEvalMemoryRecord, error) {
	return c.store.GetMemory(c.ctx, id)
}

func (c *evalStoreClient) ListMemories(
	params store.ListAgentEvalMemoriesParams,
) ([]*store.AgentEvalMemoryRecord, int, error) {
	return c.store.ListMemories(c.ctx, params)
}

func (c *evalStoreClient) UpdateMemory(
	id string,
	input store.UpdateAgentEvalMemoryInput,
) (*store.AgentEvalMemoryRecord, error) {
	return c.store.UpdateMemory(c.ctx, id, input)
}

func (c *evalStoreClient) DeleteMemory(id string) error {
	return c.store.DeleteMemory(c.ctx, id)
}
