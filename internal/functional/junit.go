package functional

import (
	"encoding/xml"
	"io"
	"strconv"

	"github.com/apix/apix/internal/runner"
)

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Time     string      `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name      string      `xml:"name,attr"`
	ClassName string      `xml:"classname,attr"`
	Time      string      `xml:"time,attr"`
	Failure   *junitIssue `xml:"failure,omitempty"`
	Error     *junitIssue `xml:"error,omitempty"`
	Skipped   *junitIssue `xml:"skipped,omitempty"`
}

type junitIssue struct {
	Message string `xml:"message,attr"`
}

// WriteJUnit encodes report as JUnit XML for CI systems.
func WriteJUnit(out io.Writer, report SuiteReport) error {
	suiteName := report.SuiteName
	if suiteName == "" {
		suiteName = "apix-functional"
	}
	js := junitSuite{
		Name:  suiteName,
		Tests: len(report.Steps),
		Time:  formatSeconds(report.DurationMs),
		Cases: make([]junitCase, 0, len(report.Steps)),
	}
	for _, step := range report.Steps {
		name := step.Name
		if name == "" {
			name = "step-" + strconv.Itoa(step.Ordinal)
		}
		tc := junitCase{
			Name:      name,
			ClassName: "apix-functional." + suiteName,
			Time:      formatSeconds(step.DurationMs),
		}
		switch step.Outcome {
		case runner.Failed:
			js.Failures++
			msg := step.Error
			if msg == "" {
				msg = "step failed"
			}
			tc.Failure = &junitIssue{Message: msg}
		case runner.Cancelled:
			js.Errors++
			tc.Error = &junitIssue{Message: "cancelled"}
		case runner.Skipped:
			js.Skipped++
			tc.Skipped = &junitIssue{Message: step.Error}
		}
		js.Cases = append(js.Cases, tc)
	}
	if _, err := io.WriteString(out, xml.Header); err != nil {
		return err
	}
	if err := xml.NewEncoder(out).Encode(js); err != nil {
		return err
	}
	_, err := io.WriteString(out, "\n")
	return err
}

func formatSeconds(ms int64) string {
	return strconv.FormatFloat(float64(max(0, ms))/1000.0, 'f', 3, 64)
}
