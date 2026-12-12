package muttest

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"
	"testing"

	"github.com/arr4n/specops"
	"github.com/arr4n/specops/types"

	"github.com/arr4n/specops/mut"
)

// TB is the interface passed to tests of Mutants. Its method set is identical
// to that of `rapid.TB` so any TB can be passed to `rapid.Check()`, and it is a
// superset of `require.TestingT`.
type TB interface {
	Helper()
	Name() string
	Log(args ...any)
	Logf(format string, args ...any)
	Error(args ...any)
	Errorf(format string, args ...any)
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Fail()
	FailNow()
	Failed() bool
	Skip(args ...any)
	Skipf(format string, args ...any)
	SkipNow()
}

// A Mutant is a [mut.Mutant] passed to a test by [Test].
type Mutant struct {
	mut.Mutant
	rec *recorder
	// baseline Mutants make no change, to test the unmutated reference code.
	baseline bool
}

// Apply is equivalent to [mut.Mutant.Apply] except that an error also
// ends the test, which results in a status of [ApplyFailed]. When [Test] runs
// its test against the unmutated reference code, Apply returns c unchanged.
func (m Mutant) Apply(c specops.Code) (specops.Code, error) {
	if m.baseline {
		m.rec.applySucceeded()
		return c, nil
	}
	out, err := m.Mutant.Apply(c)
	if m.rec == nil {
		return out, err
	}
	if err != nil {
		m.rec.applyFailed(err)
	}
	m.rec.applySucceeded()
	return out, err
}

// A Status is the outcome of testing a [Mutant].
type Status int

// Statuses of tested [Mutant]s.
const (
	// Killed Mutants failed the test.
	Killed Status = iota + 1
	// Survived Mutants passed the test and weren't tolerated.
	Survived
	// Tolerated Mutants passed the test but were tolerated by a
	// [types.Tolerance].
	Tolerated
	// NotViable Mutants failed to compile, e.g. because of a stack assertion.
	NotViable
	// Equivalent Mutants compile to the same bytecode as the original.
	Equivalent
	// Duplicate Mutants compile to the same bytecode as an earlier Mutant.
	Duplicate
	// Skipped Mutants were skipped by the test.
	Skipped
	// ApplyFailed Mutants couldn't be applied to the code under test, which
	// indicates a bug in the test or the mutation harness.
	ApplyFailed
	// NotApplied Mutants' tests ended without successfully calling
	// [Mutant.Apply], so their outcome doesn't depend on the Mutant, which
	// indicates a bug in the test.
	NotApplied
)

// String returns the name of the Status.
func (s Status) String() string {
	switch s {
	case Killed:
		return "KILLED"
	case Survived:
		return "SURVIVED"
	case Tolerated:
		return "TOLERATED"
	case NotViable:
		return "NOT VIABLE"
	case Equivalent:
		return "EQUIVALENT"
	case Duplicate:
		return "DUPLICATE"
	case Skipped:
		return "SKIPPED"
	case ApplyFailed:
		return "APPLY FAILED"
	case NotApplied:
		return "NOT APPLIED"
	default:
		return fmt.Sprintf("Status(%d)", int(s))
	}
}

// A Result is the outcome of testing a [Mutant].
type Result struct {
	mut.Mutant
	Status Status
	// Output is the test's log output, or the compilation error if NotViable.
	Output string
	// Tolerance is the Tolerance of a Tolerated Mutant, otherwise nil.
	Tolerance *types.Tolerance
}

// Test runs test against every viable Mutant of ref that compiles to bytecode
// differing from that of ref and of all other Mutants. Tests are run
// concurrently; test MUST derive the code under test by calling
// [Mutant.Apply].
//
// Before any Mutant, test is run against the unmutated ref, for which
// [Mutant.Apply] returns its argument unchanged. If test doesn't then call
// Apply and pass, t fails and Test returns nil without testing any Mutant.
//
// t fails if any Mutant has a status of [Survived], [ApplyFailed], or
// [NotApplied], or if any [types.Tolerance] annotated on ref has no Reason,
// has no Matcher, or doesn't tolerate any Mutant.
func Test(t testing.TB, ref specops.Code, test func(TB, Mutant)) []Result {
	t.Helper()
	orig, err := ref.Compile()
	if err != nil {
		t.Fatalf("%T.Compile() of reference code: %v", ref, err)
	}
	compiled := map[string]bool{string(orig): true}

	mutants := mut.Mutants(ref)
	results := make([]Result, len(mutants))
	var run []int
	for i, m := range mutants {
		r := &results[i]
		r.Mutant = m

		code, err := m.Apply(ref)
		if err != nil {
			t.Fatalf("%v.Apply(<reference code>): %v", m, err)
		}
		bytecode, err := code.Compile()
		switch {
		case err != nil:
			r.Status = NotViable
			r.Output = err.Error()
		case bytes.Equal(bytecode, orig):
			r.Status = Equivalent
		case compiled[string(bytecode)]:
			r.Status = Duplicate
		default:
			compiled[string(bytecode)] = true
			run = append(run, i)
		}
	}

	base := &recorder{name: t.Name() + "/unmutated"}
	base.run(func() { test(base, Mutant{rec: base, baseline: true}) })
	var baseErr string
	switch {
	case base.applyErr:
		baseErr = "Apply() error"
	case base.skipped:
		baseErr = "skipped"
	case !base.applied:
		baseErr = "didn't call Apply()"
	case base.failed:
		baseErr = "failed"
	}
	if baseErr != "" {
		t.Errorf("Test of unmutated reference code %s; MUST call Apply() and pass\n%s", baseErr, base.out.String())
		return nil
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for _, i := range run {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			r := &results[i]
			rec := &recorder{name: fmt.Sprintf("%s/mutant-%d", t.Name(), i)}
			rec.run(func() { test(rec, Mutant{Mutant: r.Mutant, rec: rec}) })

			r.Output = rec.out.String()
			switch {
			case rec.applyErr:
				r.Status = ApplyFailed
			case rec.skipped:
				r.Status = Skipped
			case !rec.applied:
				r.Status = NotApplied
			case rec.failed:
				r.Status = Killed
			default:
				if tol, ok := r.Mutant.Tolerance(); ok {
					r.Status = Tolerated
					r.Tolerance = tol
				} else {
					r.Status = Survived
				}
			}
		}()
	}
	wg.Wait()

	used := make(map[*types.Tolerance]bool)
	for _, r := range results {
		switch r.Status {
		case Survived:
			t.Errorf("%s %v", r.Status, r.Mutant)
		case ApplyFailed:
			t.Errorf("%s (harness bug) %v\n%s", r.Status, r.Mutant, r.Output)
		case NotApplied:
			t.Errorf("%s (test MUST call Apply()) %v\n%s", r.Status, r.Mutant, r.Output)
		case Tolerated:
			used[r.Tolerance] = true
		}
	}
	for _, tol := range mut.Tolerances(ref) {
		switch {
		case tol.Reason == "":
			t.Errorf("%T with empty Reason", tol)
		case tol.Match == nil:
			t.Errorf("%T{Reason: %q} with nil Matcher", tol, tol.Reason)
		case !used[tol]:
			t.Errorf("%T{Reason: %q} didn't tolerate any surviving mutant", tol, tol.Reason)
		}
	}
	return results
}

// A recorder is a [TB] that records failures instead of reporting them.
type recorder struct {
	name string

	mu       sync.Mutex
	out      bytes.Buffer
	failed   bool
	skipped  bool
	applyErr bool
	applied  bool
}

var _ TB = (*recorder)(nil)

// run calls fn in a new goroutine, as required for FailNow() and SkipNow(),
// treating a panic as a failure.
func (r *recorder) run(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if p := recover(); p != nil {
				r.Errorf("panic: %v", p)
			}
		}()
		fn()
	}()
	<-done
}

func (r *recorder) Helper()      {}
func (r *recorder) Name() string { return r.name }

func (r *recorder) Log(args ...any)                 { r.log(fmt.Sprintln(args...)) }
func (r *recorder) Logf(format string, args ...any) { r.log(fmt.Sprintf(format, args...) + "\n") }

func (r *recorder) log(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out.WriteString(s)
}

func (r *recorder) Error(args ...any) {
	r.Log(args...)
	r.Fail()
}

func (r *recorder) Errorf(format string, args ...any) {
	r.Logf(format, args...)
	r.Fail()
}

func (r *recorder) Fatal(args ...any) {
	r.Log(args...)
	r.FailNow()
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.Logf(format, args...)
	r.FailNow()
}

func (r *recorder) Fail() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = true
}

func (r *recorder) FailNow() {
	r.Fail()
	runtime.Goexit()
}

func (r *recorder) Failed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failed
}

func (r *recorder) Skip(args ...any) {
	r.Log(args...)
	r.SkipNow()
}

func (r *recorder) Skipf(format string, args ...any) {
	r.Logf(format, args...)
	r.SkipNow()
}

// applyFailed records err and ends the test, without marking it as failed.
func (r *recorder) applyFailed(err error) {
	r.Logf("%T.Apply(): %v", mut.Mutant{}, err)
	r.mu.Lock()
	r.applyErr = true
	r.mu.Unlock()
	runtime.Goexit()
}

// applySucceeded records that [Mutant.Apply] returned without error.
func (r *recorder) applySucceeded() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.applied = true
}

func (r *recorder) SkipNow() {
	r.mu.Lock()
	r.skipped = true
	r.mu.Unlock()
	runtime.Goexit()
}
