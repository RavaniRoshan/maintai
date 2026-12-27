package evidence

import (
	"encoding/xml"
	"strings"
)

type junitTestSuites struct {
	Suites []junitTestSuite `xml:"testsuite"`
}

type junitTestSuite struct {
	Name      string          `xml:"name,attr"`
	Tests     int             `xml:"tests,attr"`
	Failures  int             `xml:"failures,attr"`
	Errors    int             `xml:"errors,attr"`
	Skipped   int             `xml:"skipped,attr"`
	TestCases []junitTestCase `xml:"testcase"`
}

type junitTestCase struct {
	ClassName string        `xml:"classname,attr"`
	Name      string        `xml:"name,attr"`
	Failure   *junitMessage `xml:"failure"`
	Error     *junitMessage `xml:"error"`
	Skipped   *junitMessage `xml:"skipped"`
}

type junitMessage struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr"`
	Body    string `xml:",chardata"`
}

// TestOutcome captures normalized per-test outcome parsed from JUnit XML.
type TestOutcome struct {
	ID      string
	Status  string // "pass", "fail", "error", "skipped"
	Detail  string
	IsSetup bool
}

// ParseJUnitXML parses pytest/standard JUnit XML reports into deterministic test inventory.
func ParseJUnitXML(raw []byte) (map[string]TestOutcome, error) {
	// JUnit XML root may be <testsuites> or <testsuite>.
	var multi junitTestSuites
	if err := xml.Unmarshal(raw, &multi); err == nil && len(multi.Suites) > 0 {
		return extractSuites(multi.Suites), nil
	}
	var single junitTestSuite
	if err := xml.Unmarshal(raw, &single); err != nil {
		return nil, err
	}
	return extractSuites([]junitTestSuite{single}), nil
}

func extractSuites(suites []junitTestSuite) map[string]TestOutcome {
	out := make(map[string]TestOutcome)
	for _, suite := range suites {
		for _, tc := range suite.TestCases {
			id := tc.Name
			if tc.ClassName != "" {
				id = tc.ClassName + "::" + tc.Name
			}
			res := TestOutcome{ID: id, Status: "pass"}
			switch {
			case tc.Error != nil:
				res.Status = "error"
				res.Detail = tc.Error.Message + "\n" + tc.Error.Body
				res.IsSetup = isSetupErrorText(res.Detail)
			case tc.Failure != nil:
				res.Status = "fail"
				res.Detail = tc.Failure.Message + "\n" + tc.Failure.Body
				res.IsSetup = isSetupErrorText(res.Detail)
			case tc.Skipped != nil:
				res.Status = "skipped"
				res.Detail = tc.Skipped.Message
			}
			out[id] = res
		}
	}
	return out
}

func isSetupErrorText(text string) bool {
	lower := strings.ToLower(text)
	setupIndicators := []string{
		"modulenotfounderror",
		"importerror",
		"syntaxerror",
		"indentationerror",
		"collection error",
		"error collecting",
		"no module named",
	}
	for _, ind := range setupIndicators {
		if strings.Contains(lower, ind) {
			return true
		}
	}
	return false
}
