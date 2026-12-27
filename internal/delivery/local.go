package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/state"
	"github.com/google/uuid"
)

// LocalExportInput contains verified artifacts to write to an inspectable local bundle (§22).
type LocalExportInput struct {
	OutputDir    string
	Task         state.TaskRecord
	Evidence     core.VerificationEvidence
	Patch        string
	ChangedFiles []string
	Summary      string
	CheckCommand string
}

// LocalBundle records exported paths and the idempotent outbox ID.
type LocalBundle struct {
	OutboxID     string           `json:"outboxId"`
	OutputDir    string           `json:"outputDir"`
	PatchPath    string           `json:"patchPath"`
	EvidencePath string           `json:"evidencePath"`
	ReportPath   string           `json:"reportPath"`
	MetadataPath string           `json:"metadataPath"`
	Disposition  core.Disposition `json:"disposition"`
	Grade        core.Grade       `json:"grade"`
}

// ExportLocalBundle writes an outbox intent first and exports redacted local patch, evidence, and report files (B10).
func ExportLocalBundle(ctx context.Context, st *state.Store, in LocalExportInput) (LocalBundle, error) {
	if st == nil {
		return LocalBundle{}, core.InvalidInput("nil_store", "state store is required")
	}
	if in.OutputDir == "" {
		return LocalBundle{}, core.InvalidInput("empty_output_dir", "output directory is required")
	}
	if in.Evidence.Disposition == core.DispositionBlocked {
		return LocalBundle{}, core.Blocked("cannot_export_blocked", "blocked verification evidence cannot be published or exported")
	}
	if in.Evidence.Disposition == core.DispositionReady && (in.Evidence.Grade != core.GradeV3 && in.Evidence.Grade != core.GradeV4) {
		return LocalBundle{}, core.Blocked("insufficient_grade_for_ready", "ready disposition requires V3 or V4 verification")
	}

	in.Evidence = core.RedactEvidence(in.Evidence)
	in.Patch = core.Redact(in.Patch)
	in.Summary = core.Redact(in.Summary)
	in.CheckCommand = core.Redact(in.CheckCommand)

	sideEffectKey := fmt.Sprintf("%s:export:%s:%s", in.Task.TaskID, in.Evidence.CandidateTree, filepath.Clean(in.OutputDir))
	ob, _, err := st.CreateOrGetOutbox(ctx, state.OutboxRecord{
		OutboxID:      "ob_" + uuid.NewString()[:10],
		SideEffectKey: sideEffectKey,
		TaskID:        in.Task.TaskID,
		Operation:     "export",
		CandidateTree: in.Evidence.CandidateTree,
		Target:        filepath.Clean(in.OutputDir),
		Status:        "pending",
	})
	if err != nil {
		return LocalBundle{}, err
	}

	bundle := LocalBundle{
		OutboxID:     ob.OutboxID,
		OutputDir:    in.OutputDir,
		PatchPath:    filepath.Join(in.OutputDir, "patch.diff"),
		EvidencePath: filepath.Join(in.OutputDir, "evidence.json"),
		ReportPath:   filepath.Join(in.OutputDir, "report.md"),
		MetadataPath: filepath.Join(in.OutputDir, "metadata.json"),
		Disposition:  in.Evidence.Disposition,
		Grade:        in.Evidence.Grade,
	}

	if ob.Status == "completed" && ob.ResultJSON != "" && ob.ResultJSON != "{}" {
		var prev LocalBundle
		if json.Unmarshal([]byte(ob.ResultJSON), &prev) == nil && prev.OutboxID == ob.OutboxID {
			return prev, nil
		}
	}

	if err := os.MkdirAll(in.OutputDir, 0o755); err != nil {
		return LocalBundle{}, fmt.Errorf("create output bundle dir: %w", err)
	}

	if err := os.WriteFile(bundle.PatchPath, []byte(in.Patch), 0o644); err != nil {
		return LocalBundle{}, err
	}
	evBytes, err := json.MarshalIndent(in.Evidence, "", "  ")
	if err != nil {
		return LocalBundle{}, err
	}
	if err := os.WriteFile(bundle.EvidencePath, append(evBytes, '\n'), 0o644); err != nil {
		return LocalBundle{}, err
	}

	report := renderReportMarkdown(in)
	if err := os.WriteFile(bundle.ReportPath, []byte(report), 0o644); err != nil {
		return LocalBundle{}, err
	}

	metaBytes, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return LocalBundle{}, err
	}
	if err := os.WriteFile(bundle.MetadataPath, append(metaBytes, '\n'), 0o644); err != nil {
		return LocalBundle{}, err
	}

	if err := st.MarkOutboxComplete(ctx, ob.OutboxID, "completed", string(metaBytes)); err != nil {
		return LocalBundle{}, err
	}
	return bundle, nil
}

func renderReportMarkdown(in LocalExportInput) string {
	var b strings.Builder
	statusLine := fmt.Sprintf("Task %s · %s · %s", in.Task.TaskID, in.Evidence.Grade, strings.ToUpper(string(in.Evidence.Disposition)))
	if in.Evidence.Disposition == core.DispositionDraft && len(in.Evidence.Gaps) > 0 {
		statusLine = fmt.Sprintf("DRAFT (%s): %s", in.Evidence.Grade, core.Redact(in.Evidence.Gaps[0]))
	}
	b.WriteString("# " + statusLine + "\n\n")
	b.WriteString("## Summary\n")
	b.WriteString(core.Redact(nonEmpty(in.Summary, in.Task.ObjectiveSnapshot)) + "\n\n")
	b.WriteString("## Verification Evidence\n")
	b.WriteString(fmt.Sprintf("- **Base revision:** `%s`\n", in.Evidence.Base))
	b.WriteString(fmt.Sprintf("- **Candidate tree:** `%s`\n", in.Evidence.CandidateTree))
	b.WriteString(fmt.Sprintf("- **Grade / Disposition:** `%s` / `%s`\n", in.Evidence.Grade, in.Evidence.Disposition))
	b.WriteString(fmt.Sprintf("- **Witness (`%s`):** base=`%s`, candidate=`%s`\n", in.Evidence.WitnessRef, in.Evidence.BaseWitness, in.Evidence.CandidateWitness))
	b.WriteString(fmt.Sprintf("- **Suite intact:** `%t`\n", in.Evidence.SuiteIntact))
	if in.CheckCommand != "" {
		b.WriteString(fmt.Sprintf("- **Verification command:** `%s`\n", core.Redact(in.CheckCommand)))
	}
	if len(in.Evidence.Gaps) > 0 {
		b.WriteString("\n## Gaps & Disclosed Limits\n")
		for _, g := range in.Evidence.Gaps {
			b.WriteString("- " + core.Redact(g) + "\n")
		}
	}
	b.WriteString("\n## Changed Files\n")
	for _, f := range in.ChangedFiles {
		b.WriteString("- `" + f + "`\n")
	}
	return b.String()
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}
