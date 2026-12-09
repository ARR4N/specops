package muttest_test

import (
	"flag"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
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
	require.NoError(t, err, "Compile() reference")

	tests := []struct {
		name       string
		test       func(muttest.TB, []byte)
		want       muttest.Status
		wantErrors bool
	}{
		{
			name: "require",
			test: func(t muttest.TB, got []byte) {
				require.Equal(t, orig, got)
			},
			want: muttest.Killed,
		},
		{
			name: "rapid",
			test: func(t muttest.TB, got []byte) {
				rapid.Check(t, func(t *rapid.T) {
					require.Equal(t, orig, got)
				})
			},
			want: muttest.Killed,
		},
		{
			name: "FailNow stops test",
			test: func(t muttest.TB, got []byte) {
				t.FailNow()
				panic("unreachable")
			},
			want: muttest.Killed,
		},
		{
			name: "panic",
			test: func(muttest.TB, []byte) {
				panic("boom")
			},
			want: muttest.Killed,
		},
		{
			name:       "always passes",
			test:       func(muttest.TB, []byte) {},
			want:       muttest.Survived,
			wantErrors: true,
		},
		{
			name: "skip",
			test: func(t muttest.TB, _ []byte) {
				t.SkipNow()
			},
			want: muttest.Skipped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &errorRecorder{T: t}
			results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
				mutant, err := m.Apply(ref)
				require.NoErrorf(t, err, "%v.Apply(<reference>)", m)
				bc, err := mutant.Compile()
				require.NoErrorf(t, err, "%v.Apply(<reference>).Compile()", m)
				tt.test(tb, bc)
			})
			requireStatuses(t, results, tt.want)
			require.Equalf(t, tt.wantErrors, len(rec.errors) > 0, "%T.Errorf() called; got %q", t, rec.errors)
		})
	}

	t.Run("apply to different structure", func(t *testing.T) {
		rec := &errorRecorder{T: t}
		other := Code{Raw{0}, Raw{1}, Raw{2}, Raw{3}}
		results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
			_, err := m.Apply(other)
			tb.Errorf("%v.Apply(<different structure>) returned %v; MUST end test", m, err)
		})
		requireStatuses(t, results, muttest.ApplyFailed)
		require.NotEmptyf(t, rec.errors, "%T.Errorf() calls", t)
	})
}

func requireStatuses(t *testing.T, results []muttest.Result, want muttest.Status) {
	t.Helper()
	var tested int
	for _, r := range results {
		switch r.Status {
		case muttest.NotViable, muttest.Equivalent, muttest.Duplicate:
			continue
		}
		tested++
		require.Equalf(t, want, r.Status, "%v", r.Mutant)
	}
	require.NotZero(t, tested, "tested mutants")
}

func TestTestTolerances(t *testing.T) {

	const (
		eqReason     = "EQ → LT"
		unusedReason = "CALLVALUE → SUB"
	)
	withTolerance := func(tol mut.Tolerance) Code {
		return Code{
			Fn(MSTORE,
				PUSH0,
				Fn(
					mut.Tolerate(EQ, mut.ReplacedBy(LT).Because(eqReason)),
					Fn(ADD, mut.Tolerate(CALLVALUE, tol), PUSH(1)),
					PUSH(42),
				),
			),
			Fn(RETURN, PUSH0, PUSH(32)),
		}
	}

	tests := []struct {
		name       string
		tolerance  mut.Tolerance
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
			tolerance:  mut.Tolerance{Reason: "x"},
			wantErrors: []string{"nil Matcher"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ref := withTolerance(tt.tolerance)
			rec := &errorRecorder{T: t}
			results := muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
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
			require.Containsf(t, tolerated, eqReason, "%T.Tolerance.Reason of %s results", muttest.Result{}, muttest.Tolerated)

			errs := strings.Join(rec.errors, "\n")
			if len(tt.wantErrors) == 0 {
				require.Emptyf(t, rec.errors, "%T.Errorf() calls", t)
			}
			for _, want := range tt.wantErrors {
				require.Containsf(t, errs, want, "%T.Errorf() calls", t)
			}
		})
	}
}

func setFlag(t *testing.T, name, value string) {
	t.Helper()
	f := flag.Lookup(name)
	require.NotNilf(t, f, "flag.Lookup(%q)", name)
	old := f.Value.String()
	require.NoErrorf(t, flag.Set(name, value), "flag.Set(%q, %q)", name, value)
	t.Cleanup(func() {
		require.NoErrorf(t, flag.Set(name, old), "flag.Set(%q, %q)", name, old)
	})
}

func TestTestSwappableUnusedPair(t *testing.T) {
	const (
		used   = "SUB and CALLVALUE"
		unused = "CALLVALUE and CALLDATASIZE"
	)
	ref := Code{
		PUSH(7), // allows SUB to be swapped with its first operand
		Fn(MSTORE,
			PUSH0,
			mut.Fn(
				mut.Swappable(SUB).
					With(CALLVALUE).Because(used).
					With(CALLDATASIZE).Because(unused),
			),
		),
		Fn(RETURN, PUSH0, PUSH(32)),
	}

	rec := &errorRecorder{T: t}
	muttest.Test(rec, ref, func(tb muttest.TB, m muttest.Mutant) {
		if tol, ok := m.Tolerance(); !ok || tol.Reason == unused {
			tb.FailNow()
		}
	})

	errs := strings.Join(rec.errors, "\n")
	require.Containsf(t, errs, unused, "%T.Errorf() calls", t)
	require.NotContainsf(t, errs, used, "%T.Errorf() calls", t)
}
