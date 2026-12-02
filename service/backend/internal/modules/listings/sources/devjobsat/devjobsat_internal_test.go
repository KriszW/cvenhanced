package devjobsat

import (
	"encoding/json"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/extract"
)

func TestRawContractAndOpenSalary(t *testing.T) {
	j := job{
		Slug:                "x",
		EmploymentType:      &titled{Title: "Part Time/Full Time"},
		SalaryYearRangeFrom: json.Number("36862"),
		SalaryYearRangeTo:   json.Number("0"),
	}
	r := j.raw("https://en.devjobs.at/job/x")
	if r.EmploymentType != extract.FullTime {
		t.Errorf("employment %s", r.EmploymentType)
	}
	if r.Salary == nil || *r.Salary.Min != 3_686_200 || r.Salary.Max != nil || r.SalaryText != "from 36862 EUR/year" {
		t.Errorf("salary %+v %q", r.Salary, r.SalaryText)
	}
}
