package kernel_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/kernel"
)

func TestNanoIDAlphabetMatchesTSGenerator(t *testing.T) {
	if len(kernel.NanoIDAlphabet) != 62 {
		t.Fatalf("alphabet length = %d, want 62", len(kernel.NanoIDAlphabet))
	}
	seen := make(map[rune]bool)
	for _, r := range kernel.NanoIDAlphabet {
		if seen[r] {
			t.Fatalf("duplicate rune %q in alphabet", r)
		}
		seen[r] = true
	}
	for _, r := range "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		if !seen[r] {
			t.Fatalf("alphabet missing %q", r)
		}
	}
}

func TestPrefixTableMatchesIdGenerator(t *testing.T) {
	// Spot checks across the table; the full table lives in ids.go and is
	// copied from packages/database/src/utils/idGenerator.ts.
	cases := map[kernel.Namespace]string{
		kernel.NamespaceAgents:            "agt",
		kernel.NamespaceTopics:            "tpc",
		kernel.NamespaceMessages:          "msg",
		kernel.NamespaceSessions:          "ssn",
		kernel.NamespaceSessionGroups:     "sg",
		kernel.NamespaceThreads:           "thd",
		kernel.NamespaceFiles:             "file",
		kernel.NamespaceDocuments:         "docs",
		kernel.NamespaceKnowledgeBases:    "kb",
		kernel.NamespaceWorkspaces:        "ws",
		kernel.NamespaceProjects:          "prj",
		kernel.NamespaceTasks:             "task",
		kernel.NamespaceGoals:             "goal",
		kernel.NamespaceWorks:             "wk",
		kernel.NamespaceAgentSkills:       "skl",
		kernel.NamespaceMemory:            "mem",
		kernel.NamespaceGenerations:       "gen",
		kernel.NamespaceGenerationBatches: "gb",
		kernel.NamespaceGenerationTopics:  "gt",
		kernel.NamespaceChannels:          "chn",
		kernel.NamespaceChannelThreads:    "cht",
		kernel.NamespaceChatGroups:        "cg",
		kernel.NamespaceUser:              "user",
		kernel.NamespaceArtboards:         "art",
		kernel.NamespaceAgentCronJobs:     "cron",
		kernel.NamespaceBriefs:            "brf",
		kernel.NamespaceTaskComments:      "cmt",
		kernel.NamespaceConnectorLinks:    "lnk",
		kernel.NamespaceProjectSites:      "psite",
		kernel.NamespaceWorkspaceInvites:  "wsi",
		kernel.NamespaceWorkspaceAudits:   "wal",
	}
	for ns, want := range cases {
		got, ok := kernel.PrefixForNamespace(ns)
		if !ok || got != want {
			t.Errorf("PrefixForNamespace(%q) = %q, %v; want %q, true", ns, got, ok, want)
		}
		back, ok := kernel.NamespaceForPrefix(want)
		if !ok || back != ns {
			t.Errorf("NamespaceForPrefix(%q) = %q, %v; want %q, true", want, back, ok, ns)
		}
	}
	if _, ok := kernel.PrefixForNamespace("not-a-namespace"); ok {
		t.Fatal("unknown namespace should not resolve")
	}
	if kernel.IsKnownPrefix("nope") {
		t.Fatal("unknown prefix should not be accepted")
	}
}

func TestNewPrefixedID(t *testing.T) {
	for i := 0; i < 100; i++ {
		id, err := kernel.NewPrefixedID(kernel.NamespaceAgents)
		if err != nil {
			t.Fatalf("NewPrefixedID: %v", err)
		}
		prefix, body, ok := id.Split()
		if !ok || prefix != "agt" {
			t.Fatalf("Split(%q) = %q, %q, %v", id, prefix, body, ok)
		}
		if len(body) != kernel.DefaultNanoIDSize {
			t.Fatalf("body length = %d, want %d", len(body), kernel.DefaultNanoIDSize)
		}
		for _, r := range body {
			if !strings.ContainsRune(kernel.NanoIDAlphabet, r) {
				t.Fatalf("body %q contains invalid rune %q", body, r)
			}
		}
		if !id.Valid() || id.Prefix() != "agt" || id.String() != string(id) {
			t.Fatalf("id methods disagree for %q", id)
		}
	}
}

func TestNewPrefixedIDSizeAndErrors(t *testing.T) {
	id, err := kernel.NewPrefixedIDSize(kernel.NamespaceMessages, 24)
	if err != nil {
		t.Fatalf("NewPrefixedIDSize: %v", err)
	}
	_, body, ok := id.Split()
	if !ok || len(body) != 24 {
		t.Fatalf("got body %q len %d ok=%v", body, len(body), ok)
	}
	id, err = kernel.NewPrefixedIDFromPrefix("ws", 6)
	if err != nil {
		t.Fatalf("NewPrefixedIDFromPrefix: %v", err)
	}
	if _, body, ok := id.Split(); !ok || len(body) != 6 {
		t.Fatalf("prefix id invalid: %q", id)
	}
	if _, err := kernel.NewPrefixedID("bogus"); err == nil {
		t.Fatal("unknown namespace must fail")
	}
	if _, err := kernel.NewPrefixedIDFromPrefix("bogus", 8); err == nil {
		t.Fatal("unknown prefix must fail")
	}
	if _, err := kernel.NewPrefixedIDSize(kernel.NamespaceAgents, 0); err == nil {
		t.Fatal("zero size must fail")
	}
}

func TestErrorsRoundTripAndWrapping(t *testing.T) {
	base := kernel.WrapError(kernel.CodeNotFound, "agent not found", errSentinel{})
	if !strings.Contains(base.Error(), kernel.CodeNotFound) || !strings.Contains(base.Error(), "agent not found") {
		t.Fatalf("unexpected Error(): %q", base.Error())
	}
	if base.Unwrap() == nil {
		t.Fatal("wrapped cause lost")
	}
	traced := base.WithTraceID("trace-1")
	if traced.TraceID != "trace-1" || base.TraceID != "" {
		t.Fatal("WithTraceID mutated receiver or lost trace")
	}
	pb := traced.ToProto()
	if pb.GetCode() != kernel.CodeNotFound || pb.GetMessage() != "agent not found" || pb.GetTraceId() != "trace-1" {
		t.Fatalf("unexpected proto: %+v", pb)
	}
	back := kernel.ErrorFromProto(pb)
	if back.Code != traced.Code || back.Message != traced.Message || back.TraceID != traced.TraceID {
		t.Fatalf("roundtrip mismatch: %+v vs %+v", back, traced)
	}
	detail := kernel.ErrorDetailFromProto(pb)
	if detail.ToProto().GetCode() != pb.GetCode() {
		t.Fatal("detail proto conversion mismatch")
	}
	if kernel.ErrorFromProto(nil) != nil || kernel.ErrorDetailFromProto(nil) != (kernel.ErrorDetail{}) {
		t.Fatal("nil proto should map to zero values")
	}
}

type errSentinel struct{}

func (errSentinel) Error() string { return "sentinel" }

func TestErrorHelpers(t *testing.T) {
	ke := kernel.Errorf(kernel.CodeInvalidArgument, "bad %s", "input")
	if ke.Code != kernel.CodeInvalidArgument || ke.Message != "bad input" {
		t.Fatalf("unexpected Errorf result: %+v", ke)
	}
	found, ok := kernel.AsError(ke)
	if !ok || found != ke {
		t.Fatal("AsError should find *kernel.Error")
	}
	if _, ok := kernel.AsError(errSentinel{}); ok {
		t.Fatal("AsError should reject foreign error")
	}
	if d := kernel.DetailOf(ke.WithTraceID("t"), "fallback"); d.TraceID != "t" {
		t.Fatalf("DetailOf kept wrong trace id: %+v", d)
	}
	if d := kernel.DetailOf(errSentinel{}, "fallback"); d.Code != kernel.CodeInternal || d.TraceID != "fallback" || d.Message != "sentinel" {
		t.Fatalf("DetailOf foreign error mismatch: %+v", d)
	}
	if d := kernel.DetailOf(nil, "x"); d != (kernel.ErrorDetail{}) {
		t.Fatalf("DetailOf(nil) = %+v", d)
	}
}

func TestDeterministicNanoIDReaderAndRejection(t *testing.T) {
	// 255 is rejected (>=248); 0/1/2 map to alphabet[0..2].
	body, err := kernel.NewNanoIDFromReader(3, bytes.NewReader([]byte{0, 255, 1, 2, 3}))
	if err != nil {
		t.Fatalf("NewNanoIDFromReader: %v", err)
	}
	want := string([]byte{kernel.NanoIDAlphabet[0], kernel.NanoIDAlphabet[1], kernel.NanoIDAlphabet[2]})
	if body != want {
		t.Fatalf("body = %q, want %q", body, want)
	}
	if _, err := kernel.NewNanoIDFromReader(2, bytes.NewReader([]byte{255, 255})); err == nil {
		t.Fatal("exhausted reader should error")
	}
	if _, err := kernel.NewNanoID(0); err == nil {
		t.Fatal("zero size should error")
	}
}
