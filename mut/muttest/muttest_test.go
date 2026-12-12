package muttest_test

import (
	"bytes"
	"flag"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/arr4n/specops/types"
	"pgregory.net/rapid"

	. "github.com/arr4n/specops" //lint:ignore ST1001 SpecOps DSL is designed to be dot-imported

	"github.com/arr4n/specops/mut"
	"github.com/arr4n/specops/mut/muttest"
)

var _ rapid.TB = muttest.TB(nil)

func code() Code {
	return Code{
		Fn(MSTORE, PUSH0, Fn(EQ, CALLVALUE, PUSH(42))),
		Fn(RETURN, PUSH0, PUSH(32)),
	}
}

// errorRecorder is a [testing.TB] that records, instead of reporting, calls to
// Errorf.
type errorRecorder struct {
	*testing.T
	mu     sync.Mutex
	errors []string
}

func (r *errorRecorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func TestTest(t *testing.T) {
	// Every killed mutant would otherwise write a fail file and be minimised.
	setFlag(t, "rapid.nofailfile", "true")
	setFlag(t, "rapid.shrinktime", "1ns")

	ref := code()
	orig, err := ref.Compile()
	if err != nil {
		t.Fatalf("%T.Compile() of reference error %v", ref, err)
	}
	fatalIfModified := func(t muttest.TB, got []byte) {
		if !bytes.Equal(orig, got) {
			t.Fatalf("Bytecode got %#x; want %#x", got, orig)
		}
	}

	modified := func(got []byte) bool { return !bytes.Equal(orig, got) }

	tests := []struct {
		name string
		test func(muttest.TB, []byte)
		want muttest.Status
		// wantUnmutatedError is whether the test fails on the unmutated
		// reference code, in which case no Mutants are tested.
		wantUnmutatedError bool
		wantErrors         bool
	}{
		{
			name: "Fatalf",
			test: fatalIfModified,
			want: muttest.Killed,
		},
		{
			name: "rapid",
			test: func(t muttest.TB, got []byte) {
				rapid.Check(t, func(t *rapid.T) {
					fatalIfModified(t, got)
				})
			},
			want: muttest.Killed,
		},
		{
			name: "FailNow stops test",
			test: func(t muttest.TB, got []byte) {
				if modified(got) {
					t.FailNow()
					panic("unreachable")
				}
			},
			want: muttest.Killed,
		},
		{
			name: "panic",
			test: func(_ muttest.TB, got []byte) {
				if modified(got) {
					panic("boom")
				}
			},
			want: muttest.Killed,
		},
		{
			name: "always fails",
			test: func(t muttest.TB, _ []byte) {
				t.FailNow()
			},
			wantUnmutatedError: true,
		},
		{
			name: "always panics",
			test: func(muttest.TB, []byte) {
				panic("boom")
			},
			wantUnmutatedError: true,
		},
		{
			name: "always skips",
			test: func(t muttest.TB, _ []byte) {
				t.SkipNow()
			},
			wantUnmutatedError: true,
		},
		{
			name:       "always passes",
			test:       func(muttest.TB, []byte) {},
			want:       muttest.Survived,
			wantErrors: true,
		},
		{
			name: "skip",
			test: func(t muttest.TB, got []byte) {
				if modified(got) {
					t.SkipNow()
				}
			},
			want: muttest.Skipped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &errorRecorder{T: t}
			results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
				if bc, ok := applyAndCompile(t, m, ref); ok {
					tt.test(tb, bc)
				}
			})
			if tt.wantUnmutatedError {
				checkUnmutatedError(t, rec, results)
				return
			}
			checkStatuses(t, results, tt.want)
			if got := len(rec.errors) > 0; got != tt.wantErrors {
				t.Errorf("%T.Errorf() called = %t; want %t; calls: %q", t, got, tt.wantErrors, rec.errors)
			}
		})
	}

	t.Run("never calls Apply", func(t *testing.T) {
		rec := &errorRecorder{T: t}
		results := muttest.Test(rec, ref, func(muttest.TB, muttest.Mutant) {})
		checkUnmutatedError(t, rec, results)
	})

	t.Run("fails without calling Apply", func(t *testing.T) {
		rec := &errorRecorder{T: t}
		var unmutatedDone atomic.Bool // the unmutated code is tested first
		results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
			if !unmutatedDone.Swap(true) {
				applyAndCompile(t, m, ref)
				return
			}
			tb.FailNow()
		})
		checkStatuses(t, results, muttest.NotApplied)
		if len(rec.errors) == 0 {
			t.Errorf("%T.Errorf() not called", t)
		}
	})

	t.Run("apply to different structure", func(t *testing.T) {
		rec := &errorRecorder{T: t}
		other := Code{Raw{0}, Raw{1}, Raw{2}, Raw{3}}
		results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
			// Apply() of the unmutated code returns its argument unchanged.
			if _, err := m.Apply(other); err != nil {
				tb.Errorf("%v.Apply(<different structure>) returned error %v; MUST end test", m, err)
			}
		})
		checkStatuses(t, results, muttest.ApplyFailed)
		if len(rec.errors) == 0 {
			t.Errorf("%T.Errorf() not called", t)
		}
	})
}

// applyAndCompile returns the compiled result of m.Apply(ref), reporting any
// error on t, which MUST NOT be used to end the test as this is a different
// goroutine.
func applyAndCompile(t *testing.T, m muttest.Mutant, ref Code) ([]byte, bool) {
	mutant, err := m.Apply(ref)
	if err != nil {
		t.Errorf("%v.Apply(<reference>) error %v", m, err)
		return nil, false
	}
	bc, err := mutant.Compile()
	if err != nil {
		t.Errorf("%v.Apply(<reference>).Compile() error %v", m, err)
		return nil, false
	}
	return bc, true
}

func checkUnmutatedError(t *testing.T, rec *errorRecorder, results []muttest.Result) {
	t.Helper()
	if results != nil {
		t.Errorf("muttest.Test() got %d results; want nil", len(results))
	}
	if errs := strings.Join(rec.errors, "\n"); !strings.Contains(errs, "unmutated reference code") {
		t.Errorf("%T.Errorf() calls %q; missing unmutated reference code", t, rec.errors)
	}
}

func checkStatuses(t *testing.T, results []muttest.Result, want muttest.Status) {
	t.Helper()
	var tested int
	for _, r := range results {
		switch r.Status {
		case muttest.NotViable, muttest.Equivalent, muttest.Duplicate:
			continue
		}
		tested++
		if r.Status != want {
			t.Errorf("%v status got %v; want %v", r.Mutant, r.Status, want)
		}
	}
	if tested == 0 {
		t.Error("No mutants tested")
	}
}

func TestTestTolerances(t *testing.T) {

	const (
		eqReason     = "EQ → LT"
		unusedReason = "CALLVALUE → SUB"
	)
	withTolerance := func(tol types.Tolerance) Code {
		return Code{
			Fn(MSTORE,
				PUSH0,
				Fn(
					EQ.Tolerate(mut.ReplacedBy(LT).Because(eqReason)),
					Fn(ADD, CALLVALUE.Tolerate(tol), PUSH(1)),
					PUSH(42),
				),
			),
			Fn(RETURN, PUSH0, PUSH(32)),
		}
	}

	tests := []struct {
		name       string
		tolerance  types.Tolerance
		wantErrors []string
	}{
		{
			name:       "all used",
			tolerance:  mut.ReplacedBy(mut.Any()).Because("anything"),
			wantErrors: nil,
		},
		{
			name:       "unused",
			tolerance:  mut.ReplacedBy(SUB).Because(unusedReason),
			wantErrors: []string{unusedReason, "didn't tolerate"},
		},
		{
			name:       "empty reason",
			tolerance:  mut.ReplacedBy(mut.Any()).Because(""),
			wantErrors: []string{"empty Reason"},
		},
		{
			name:       "nil matcher",
			tolerance:  types.Tolerance{Reason: "x"},
			wantErrors: []string{"nil Matcher"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := withTolerance(tt.tolerance)
			rec := &errorRecorder{T: t}
			orig, err := ref.Compile()
			if err != nil {
				t.Fatalf("%T.Compile() of reference error %v", ref, err)
			}
			results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
				bc, ok := applyAndCompile(t, m, ref)
				if !ok || bytes.Equal(bc, orig) {
					return
				}
				if _, ok := m.Tolerance(); !ok {
					tb.FailNow()
				}
			})

			var tolerated []string
			for _, r := range results {
				if r.Status == muttest.Tolerated {
					tolerated = append(tolerated, r.Tolerance.Reason)
				}
			}
			if !slices.Contains(tolerated, eqReason) {
				t.Errorf("%T.Tolerance.Reason of %v results %q; missing %q", muttest.Result{}, muttest.Tolerated, tolerated, eqReason)
			}

			errs := strings.Join(rec.errors, "\n")
			if len(tt.wantErrors) == 0 && len(rec.errors) > 0 {
				t.Errorf("%T.Errorf() calls %q; want none", t, rec.errors)
			}
			for _, want := range tt.wantErrors {
				if !strings.Contains(errs, want) {
					t.Errorf("%T.Errorf() calls %q; missing %q", t, rec.errors, want)
				}
			}
		})
	}
}

func setFlag(t *testing.T, name, value string) {
	t.Helper()
	f := flag.Lookup(name)
	if f == nil {
		t.Fatalf("flag.Lookup(%q) got nil", name)
	}
	old := f.Value.String()
	if err := flag.Set(name, value); err != nil {
		t.Fatalf("flag.Set(%q, %q) error %v", name, value, err)
	}
	t.Cleanup(func() {
		if err := flag.Set(name, old); err != nil {
			t.Errorf("flag.Set(%q, %q) error %v", name, old, err)
		}
	})
}

func TestTestSwappedWithNextUnused(t *testing.T) {
	const (
		used   = "SUB and CALLVALUE"
		unused = "CALLVALUE and CALLDATASIZE"
	)
	ref := Code{
		PUSH(7), // allows SUB to be swapped with its first operand
		Fn(MSTORE,
			PUSH0,
			Fn(
				SUB.Tolerate(mut.SwappedWithNext().Because(used)),
				CALLVALUE.Tolerate(mut.SwappedWithNext().Because(unused)),
				CALLDATASIZE,
			),
		),
		Fn(RETURN, PUSH0, PUSH(32)),
	}

	orig, err := ref.Compile()
	if err != nil {
		t.Fatalf("%T.Compile() of reference error %v", ref, err)
	}
	rec := &errorRecorder{T: t}
	muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
		bc, ok := applyAndCompile(t, m, ref)
		if !ok || bytes.Equal(bc, orig) {
			return
		}
		if tol, ok := m.Tolerance(); !ok || tol.Reason == unused {
			tb.FailNow()
		}
	})

	errs := strings.Join(rec.errors, "\n")
	if !strings.Contains(errs, unused) {
		t.Errorf("%T.Errorf() calls %q; missing %q", t, rec.errors, unused)
	}
	if strings.Contains(errs, used) {
		t.Errorf("%T.Errorf() calls %q; contains %q", t, rec.errors, used)
	}
}

// userHolder is a user-defined [types.BytecodeHolder].
type userHolder Code

func (h userHolder) Bytecode() ([]byte, error)     { return Code(h).Compile() }
func (h userHolder) Bytecoders() []types.Bytecoder { return Code(h) }

func TestTestUserDefinedHolderTolerances(t *testing.T) {
	tests := []struct {
		name      string
		tolerance types.Tolerance
		wantError string
	}{
		{
			name:      "empty reason",
			tolerance: mut.ReplacedBy(mut.Any()).Because(""),
			wantError: "empty Reason",
		},
		{
			name:      "unused",
			tolerance: mut.ReplacedBy(SUB).Because("CALLVALUE → SUB"),
			wantError: "didn't tolerate",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := Code{
				userHolder{Fn(MSTORE, PUSH0, CALLVALUE.Tolerate(tt.tolerance))},
				Fn(RETURN, PUSH0, PUSH(32)),
			}
			orig, err := ref.Compile()
			if err != nil {
				t.Fatalf("%T.Compile() of reference error %v", ref, err)
			}
			rec := &errorRecorder{T: t}
			muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
				if bc, ok := applyAndCompile(t, m, ref); ok && !bytes.Equal(bc, orig) {
					tb.FailNow()
				}
			})
			if errs := strings.Join(rec.errors, "\n"); !strings.Contains(errs, tt.wantError) {
				t.Errorf("%T.Errorf() calls %q; missing %q", t, rec.errors, tt.wantError)
			}
		})
	}
}
