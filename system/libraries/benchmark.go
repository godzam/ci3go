package libraries

import (
	"fmt"
	"strings"
	"time"
)

// Benchmark = library benchmark CI3.
type Benchmark struct{ marks map[string]time.Time }

func (b *Benchmark) Mark(name string) {
	if b.marks == nil {
		b.marks = map[string]time.Time{}
	}
	b.marks[name] = time.Now()
}

func (b *Benchmark) ElapsedTime(from, to string) time.Duration {
	a, ok := b.marks[from]
	if !ok {
		return 0
	}
	z, ok := b.marks[to]
	if !ok {
		z = time.Now()
	}
	return z.Sub(a)
}

// UnitTest = library unit_test CI3. Untuk tes proyek, "go test" lebih dianjurkan.
type UnitTest struct{ Results []UnitResult }

type UnitResult struct {
	Name, Got, Expected string
	Passed              bool
}

func (u *UnitTest) Run(got, expected any, name string) bool {
	r := UnitResult{Name: name, Got: fmt.Sprintf("%T(%v)", got, got), Expected: fmt.Sprintf("%T(%v)", expected, expected)}
	r.Passed = r.Got == r.Expected
	u.Results = append(u.Results, r)
	return r.Passed
}

func (u *UnitTest) Report() string {
	var b strings.Builder
	for _, r := range u.Results {
		status := "LOLOS"
		if !r.Passed {
			status = "GAGAL"
		}
		fmt.Fprintf(&b, "%s %s: dapat %s, harapan %s\n", status, r.Name, r.Got, r.Expected)
	}
	return b.String()
}
