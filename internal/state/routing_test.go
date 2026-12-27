package state

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func TestInferenceReservationSerializesSharedBudget(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	st, err := OpenStore(ctx, filepath.Join(dir, "state.db"), filepath.Join(dir, "artifacts"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, id := range []string{"one", "two"} {
		wg.Go(func() {
			results <- st.ReserveInferenceProbe(ctx, InferenceAttempt{RunID: id, TaskID: id}, []InferenceCharge{{Bucket: "installation", Metric: "cost", Amount: 8, Limit: 10}})
		})
	}
	wg.Wait()
	close(results)
	var admitted int
	for err := range results {
		if err == nil {
			admitted++
		}
	}
	if admitted != 1 {
		t.Fatalf("admitted %d runs", admitted)
	}
}

func TestInferenceSettlementKeepsUnknownExposureAndIsReplaySafe(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	st, err := OpenStore(ctx, filepath.Join(dir, "state.db"), filepath.Join(dir, "artifacts"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	reserve := func(id string, amount int64) error {
		return st.ReserveInferenceProbe(ctx, InferenceAttempt{RunID: id, TaskID: id}, []InferenceCharge{{Bucket: "installation", Metric: "cost", Amount: amount, Limit: 10}})
	}
	if err := reserve("first", 8); err != nil {
		t.Fatal(err)
	}
	if err := st.SettleInference(ctx, "first", "unavailable", map[string]int64{"slots": 0}); err != nil {
		t.Fatal(err)
	}
	if err := st.SettleInference(ctx, "first", "proposed", map[string]int64{"cost": 0}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = OpenStore(ctx, filepath.Join(dir, "state.db"), filepath.Join(dir, "artifacts"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := reserve("second", 3); err == nil {
		t.Fatal("replay released uncertain provider exposure")
	}
	charges, err := st.InferenceCharges(ctx, "first")
	if err != nil || len(charges) != 1 || charges[0].Actual != nil {
		t.Fatalf("charges=%+v err=%v", charges, err)
	}
}

func TestInferenceReconciliationReleasesSlotWithoutForgivingCost(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := OpenStore(ctx, filepath.Join(dir, "state.db"), filepath.Join(dir, "artifacts"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	attempt := InferenceAttempt{RunID: "lost", TaskID: "task"}
	charges := []InferenceCharge{{Bucket: "installation", Metric: "slots", Amount: 1, Limit: 1}, {Bucket: "installation", Metric: "cost", Amount: 50, Limit: 50}}
	if err := st.ReserveInferenceProbe(ctx, attempt, charges); err != nil {
		t.Fatal(err)
	}
	if err := st.ReconcileInference(ctx, "wrong-task", attempt.RunID, "local:operator"); err == nil {
		t.Fatal("accepted reconciliation for another task")
	}
	if err := st.ReconcileInference(ctx, attempt.TaskID, attempt.RunID, "local:operator"); err != nil {
		t.Fatal(err)
	}
	got, err := st.InferenceCharges(ctx, attempt.RunID)
	if err != nil || len(got) != 2 || got[0].Metric != "cost" || got[0].Actual != nil || got[1].Actual == nil || *got[1].Actual != 0 {
		t.Fatalf("reconciled charges=%+v err=%v", got, err)
	}
}
