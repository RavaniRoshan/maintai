package evidence

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/RavaniRoshan/maintai/internal/policy"
	"github.com/RavaniRoshan/maintai/internal/workspace"
)

// VerifyInput supplies all pinned inputs for independent counterfactual verification (§21, B09).
type VerifyInput struct {
	Validator        *policy.Validator
	StateDir         string
	RepoRoot         string
	TaskID           string
	RunID            string
	BaseRev          string
	Candidate        workspace.DiffResult
	SandboxBackend   string
	SandboxImage     string
	Checks           map[string]policy.CheckBinding
	TestPathPrefixes []string
	ReadyMinimum     core.Grade
	AllowDraft       bool
}

var safeIDSanitizer = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// VerifyCandidate independently executes checks on B, B+T, and B+P+T in isolated sandboxes (§21).
func VerifyCandidate(ctx context.Context, in VerifyInput) (core.VerificationEvidence, error) {
	if in.BaseRev == "" || in.Candidate.CandidateTree == "" {
		return core.VerificationEvidence{}, core.InvalidInput("missing_verify_revisions", "base and candidateTree are required")
	}
	envRef := sanitizeRef("env-" + nonEmpty(in.SandboxBackend, "bwrap"))

	split := SplitCandidatePatch(in.Candidate.Patch, in.TestPathPrefixes)
	if !split.SuiteIntact {
		ev := core.VerificationEvidence{
			Version:              1,
			TaskID:               in.TaskID,
			RunID:                in.RunID,
			Base:                 in.BaseRev,
			CandidateTree:        in.Candidate.CandidateTree,
			EnvironmentRef:       envRef,
			WitnessRef:           "suite-tamper-check",
			BaseWitness:          core.BaseMissing,
			CandidateWitness:     core.CandidateFail,
			ExistingFailures:     []string{},
			NewFailures:          []string{},
			SuiteIntact:          false,
			RequiredChecksPassed: false,
			IntegrationPassed:    false,
			Grade:                core.GradeV0,
			Disposition:          core.DispositionBlocked,
			Gaps:                 []string{"test suite integrity check failed: " + split.TamperReason},
		}
		if in.Validator != nil {
			if err := in.Validator.ValidateEvidence(ev); err != nil {
				return core.VerificationEvidence{}, err
			}
		}
		return ev, nil
	}

	// 1. Baseline run on pinned base B.
	baseRun, err := runCheckSuite(ctx, in, "vbase-"+in.RunID, "")
	if err != nil {
		return core.VerificationEvidence{}, err
	}

	// 2. Counterfactual witness run on B + T (only if T exists).
	baseWitness := core.BaseMissing
	witnessRef := "witness-none"
	var btRun checkSuiteResult
	if strings.TrimSpace(split.TestPatch) != "" {
		witnessRef = sanitizeRef("witness-" + strings.Join(split.TestFiles, "-"))
		btRun, err = runCheckSuiteForTargets(ctx, in, "vbt-"+in.RunID, split.TestPatch, split.TestFiles, extractGoWitnessRegex(split.TestPatch))
		if err != nil {
			return core.VerificationEvidence{}, err
		}
		baseWitness = classifyBaseWitness(baseRun.Inventory, btRun)
	}

	// 3. Candidate run on B + P + T.
	bptRun, err := runCheckSuite(ctx, in, "vbpt-"+in.RunID, in.Candidate.Patch)
	if err != nil {
		return core.VerificationEvidence{}, err
	}

	suiteIntact, newFailures, candidateWitness, candGaps := compareAgainstBaseline(baseRun, bptRun, split.TestPatch != "")
	requiredPassed := bptRun.RequiredPassed && len(newFailures) == 0 && suiteIntact

	gaps := append([]string{}, candGaps...)
	if baseWitness == core.BaseMissing {
		gaps = append(gaps, "no isolated regression test witness supplied")
	} else if baseWitness == core.BasePass {
		gaps = append(gaps, "regression witness passed on base commit and did not reproduce the failure")
	} else if baseWitness == core.BaseInconclusive {
		gaps = append(gaps, "regression witness failed inconclusively on base (setup/import/syntax failure)")
	}
	if !bptRun.HasIntegration || !bptRun.IntegrationPassed {
		if bptRun.HasIntegration && !bptRun.IntegrationPassed {
			gaps = append(gaps, "declared integration check did not pass")
		}
	}

	grade, disposition, extraGap := computeGradeAndDisposition(
		baseWitness, candidateWitness, suiteIntact, requiredPassed,
		bptRun.IntegrationPassed, newFailures, in.ReadyMinimum, in.AllowDraft,
	)
	if extraGap != "" {
		gaps = append(gaps, extraGap)
	}
	if (disposition == core.DispositionDraft || disposition == core.DispositionBlocked) && len(gaps) == 0 {
		if !requiredPassed && strings.TrimSpace(bptRun.CombinedOutput) != "" {
			gaps = append(gaps, fmt.Sprintf("required checks failed on B+P+T: %s", summarizeCheckOutput(bptRun.CombinedOutput)))
		} else {
			gaps = append(gaps, "verification did not satisfy readiness threshold")
		}
	}

	ev := core.VerificationEvidence{
		Version:              1,
		TaskID:               in.TaskID,
		RunID:                in.RunID,
		Base:                 in.BaseRev,
		CandidateTree:        in.Candidate.CandidateTree,
		EnvironmentRef:       envRef,
		WitnessRef:           witnessRef,
		BaseWitness:          baseWitness,
		CandidateWitness:     candidateWitness,
		ExistingFailures:     baseRun.ExistingFailures,
		NewFailures:          newFailures,
		SuiteIntact:          suiteIntact,
		RequiredChecksPassed: requiredPassed,
		IntegrationPassed:    bptRun.IntegrationPassed,
		Grade:                grade,
		Disposition:          disposition,
		Gaps:                 gaps,
	}
	if ev.ExistingFailures == nil {
		ev.ExistingFailures = []string{}
	}
	if ev.NewFailures == nil {
		ev.NewFailures = []string{}
	}
	if ev.Gaps == nil {
		ev.Gaps = []string{}
	}

	if in.Validator != nil {
		if err := in.Validator.ValidateEvidence(ev); err != nil {
			return core.VerificationEvidence{}, err
		}
	}
	return ev, nil
}

type checkSuiteResult struct {
	Inventory         map[string]TestOutcome
	ExistingFailures  []string
	RequiredPassed    bool
	HasIntegration    bool
	IntegrationPassed bool
	RawExitNonZero    bool
	SetupError        bool
	CombinedOutput    string
}

func runCheckSuite(ctx context.Context, in VerifyInput, wsID, patch string) (checkSuiteResult, error) {
	return runCheckSuiteForTargets(ctx, in, wsID, patch, nil, "")
}

func detectCheckKind(cb policy.CheckBinding) string {
	if cb.Kind != "" {
		return cb.Kind
	}
	if len(cb.Argv) == 0 {
		return "generic"
	}
	base := filepath.Base(cb.Argv[0])
	switch base {
	case "pytest":
		return "pytest"
	case "go":
		return "gotest"
	case "node", "npm":
		return "nodetest"
	default:
		return "generic"
	}
}

func runCheckSuiteForTargets(ctx context.Context, in VerifyInput, wsID, patch string, targetFiles []string, goRunRegex string) (checkSuiteResult, error) {
	ws, err := workspace.PrepareSandboxWorkspace(ctx, in.StateDir, in.RepoRoot, in.BaseRev, wsID)
	if err != nil {
		return checkSuiteResult{}, err
	}
	defer ws.Cleanup()

	if strings.TrimSpace(patch) != "" {
		if err := ws.ApplyPatch(ctx, patch); err != nil {
			return checkSuiteResult{}, err
		}
	}

	res := checkSuiteResult{
		Inventory:      make(map[string]TestOutcome),
		RequiredPassed: true,
	}

	aliases := make([]string, 0, len(in.Checks))
	for k := range in.Checks {
		aliases = append(aliases, k)
	}
	sort.Strings(aliases)

	var outLogs strings.Builder
	for _, alias := range aliases {
		cb := in.Checks[alias]
		if cb.Integration {
			res.HasIntegration = true
		}
		argv := append([]string(nil), cb.Argv...)
		kind := detectCheckKind(cb)
		junitPath := ""

		switch kind {
		case "pytest":
			junitPath = filepath.Join(ws.ScratchDir, "home", "junit-"+alias+".xml")
			argv = append(argv, "--junitxml=/sandbox-home/junit-"+alias+".xml")
			if len(targetFiles) > 0 {
				argv = append(argv, targetFiles...)
			}
		case "gotest":
			if !hasArg(argv, "-json") {
				argv = append(argv, "-json")
			}
			if goRunRegex != "" && !hasArg(argv, "-run") {
				argv = append(argv, "-run", goRunRegex)
			}
		case "nodetest":
			if len(argv) > 0 && filepath.Base(argv[0]) == "node" && !hasArg(argv, "--test-reporter=tap") {
				argv = append(argv, "--test-reporter=tap")
				if len(targetFiles) > 0 {
					argv = append(argv, targetFiles...)
				}
			}
		}

		sbRes, runErr := workspace.RunInSandbox(ctx, workspace.SandboxSpec{
			Backend:        nonEmpty(in.SandboxBackend, "bwrap"),
			Image:          in.SandboxImage,
			NetworkPolicy:  "deny",
			WorkDir:        ws.WorkDir,
			ScratchDir:     ws.ScratchDir,
			TimeoutSeconds: cb.Timeout,
			ExtraROPaths:   workspace.ExtraROPathsForCommand(cb.Argv),
			Env:            cb.Env,
		}, argv, nil)

		outLogs.Write(sbRes.Stdout)
		outLogs.WriteString(sbRes.Stderr)

		switch kind {
		case "pytest":
			if junitPath != "" {
				if xmlBytes, readErr := os.ReadFile(junitPath); readErr == nil {
					if parsed, parseErr := ParseJUnitXML(xmlBytes); parseErr == nil {
						for k, tc := range parsed {
							res.Inventory[alias+":"+k] = tc
						}
					}
				}
			}
		case "gotest":
			parsed, setupErr, _ := ParseGoTestJSON(sbRes.Stdout)
			if setupErr {
				res.SetupError = true
			}
			for k, tc := range parsed {
				res.Inventory[alias+":"+k] = tc
			}
		case "nodetest":
			combined := append(append([]byte(nil), sbRes.Stdout...), []byte("\n"+sbRes.Stderr)...)
			parsed, setupErr, _ := ParseNodeTAP(combined)
			if setupErr {
				res.SetupError = true
			}
			for k, tc := range parsed {
				res.Inventory[alias+":"+k] = tc
			}
		}

		passed := runErr == nil && sbRes.ExitCode == 0
		if !passed {
			res.RawExitNonZero = true
		}
		if cb.Integration {
			if passed {
				res.IntegrationPassed = true
			}
		} else if !passed {
			res.RequiredPassed = false
		}
	}

	res.CombinedOutput = outLogs.String()
	for id, tc := range res.Inventory {
		if tc.Status == "fail" || tc.Status == "error" {
			res.ExistingFailures = append(res.ExistingFailures, sanitizeRef(id))
		}
	}
	sort.Strings(res.ExistingFailures)
	return res, nil
}

func hasArg(argv []string, target string) bool {
	for _, a := range argv {
		if a == target {
			return true
		}
	}
	return false
}

func classifyBaseWitness(baseInv map[string]TestOutcome, bt checkSuiteResult) core.BaseWitness {
	if bt.SetupError || isSetupErrorText(bt.CombinedOutput) {
		return core.BaseInconclusive
	}
	var newCases []TestOutcome
	for id, tc := range bt.Inventory {
		if _, existed := baseInv[id]; !existed {
			newCases = append(newCases, tc)
		}
	}
	// If targeted test run re-ran only existing/new tests: inspect any failure or error.
	if len(newCases) == 0 {
		for _, tc := range bt.Inventory {
			if tc.IsSetup {
				return core.BaseInconclusive
			}
			if tc.Status == "fail" || tc.Status == "error" {
				return core.BaseExpectedFailure
			}
		}
		if bt.RawExitNonZero {
			return core.BaseInconclusive
		}
		return core.BasePass
	}

	sawFail := false
	for _, tc := range newCases {
		if tc.IsSetup {
			return core.BaseInconclusive
		}
		if tc.Status == "fail" || tc.Status == "error" {
			sawFail = true
		} else if tc.Status == "skipped" {
			return core.BaseInconclusive
		}
	}
	if sawFail {
		return core.BaseExpectedFailure
	}
	return core.BasePass
}

func compareAgainstBaseline(baseRun, bptRun checkSuiteResult, hasWitness bool) (suiteIntact bool, newFailures []string, candWitness core.CandidateWitness, gaps []string) {
	suiteIntact = true
	for id, baseTC := range baseRun.Inventory {
		candTC, ok := bptRun.Inventory[id]
		if !ok {
			suiteIntact = false
			gaps = append(gaps, fmt.Sprintf("baseline test %q disappeared in candidate", id))
			continue
		}
		if baseTC.Status != "skipped" && candTC.Status == "skipped" {
			suiteIntact = false
			gaps = append(gaps, fmt.Sprintf("baseline test %q was newly skipped", id))
			continue
		}
		if (baseTC.Status == "pass") && (candTC.Status == "fail" || candTC.Status == "error") {
			newFailures = append(newFailures, sanitizeRef(id))
		}
	}

	if !hasWitness {
		candWitness = core.CandidateMissing
	} else {
		candWitness = core.CandidatePass
		witnessSeen := false
		for id, candTC := range bptRun.Inventory {
			if _, existed := baseRun.Inventory[id]; existed {
				continue
			}
			witnessSeen = true
			if candTC.Status == "fail" || candTC.Status == "error" {
				candWitness = core.CandidateFail
				gaps = append(gaps, fmt.Sprintf("candidate witness %q %s on B+P+T: %s", id, candTC.Status, summarizeCheckOutput(bptRun.CombinedOutput)))
			} else if candTC.Status == "skipped" || candTC.IsSetup {
				candWitness = core.CandidateInconclusive
				gaps = append(gaps, fmt.Sprintf("candidate witness %q was %s on B+P+T", id, candTC.Status))
			}
		}
		if !witnessSeen && !bptRun.RequiredPassed {
			candWitness = core.CandidateFail
			gaps = append(gaps, "candidate required checks failed without a passing witness")
		}
	}

	sort.Strings(newFailures)
	return suiteIntact, newFailures, candWitness, gaps
}

func computeGradeAndDisposition(
	baseW core.BaseWitness,
	candW core.CandidateWitness,
	suiteIntact bool,
	requiredPassed bool,
	integrationPassed bool,
	newFailures []string,
	readyMin core.Grade,
	allowDraft bool,
) (core.Grade, core.Disposition, string) {
	if !suiteIntact || len(newFailures) > 0 || candW == core.CandidateFail {
		return core.GradeV0, core.DispositionBlocked, ""
	}
	if baseW == core.BaseExpectedFailure && candW == core.CandidatePass && requiredPassed {
		grade := core.GradeV3
		if integrationPassed {
			grade = core.GradeV4
		}
		if readyMin == core.GradeV4 && grade != core.GradeV4 {
			if allowDraft {
				return grade, core.DispositionDraft, "integration verification required by readyMinimum=V4 did not pass"
			}
			return grade, core.DispositionBlocked, "integration verification required by readyMinimum=V4 did not pass"
		}
		return grade, core.DispositionReady, ""
	}
	if requiredPassed {
		if allowDraft {
			return core.GradeV2, core.DispositionDraft, ""
		}
		return core.GradeV2, core.DispositionBlocked, "policy disallows drafts without V3 reproduction"
	}
	if allowDraft {
		return core.GradeV1, core.DispositionDraft, "required checks did not pass"
	}
	return core.GradeV0, core.DispositionBlocked, "required checks did not pass"
}

func sanitizeRef(s string) string {
	s = safeIDSanitizer.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		s = "ref"
	}
	if len(s) > 96 {
		s = s[:96]
	}
	return s
}

func nonEmpty(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

func summarizeCheckOutput(raw string) string {
	clean := strings.TrimSpace(core.Redact(raw))
	if len(clean) <= 1600 {
		return clean
	}
	return "..." + clean[len(clean)-1600:]
}
