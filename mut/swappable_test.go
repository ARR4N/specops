package mut_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	. "github.com/arr4n/specops" //lint:ignore ST1001 SpecOps DSL is designed to be dot-imported

	"github.com/arr4n/specops/mut"
)

func TestSwappableCompilesIdentically(t *testing.T) {
	tests := []struct {
		name      string
		got, want Code
	}{
		{
			name: "plain Code",
			got:  Code{mut.Swappable(CALLVALUE).With(CALLDATASIZE).Because("x").With(ADD).Because("y")},
			want: Code{CALLVALUE, CALLDATASIZE, ADD},
		},
		{
			name: "operator and first operand in Fn",
			got:  Code{mut.Fn(mut.Swappable(SUB).With(CALLVALUE).Because("x"), CALLDATASIZE)},
			want: Code{Fn(SUB, CALLVALUE, CALLDATASIZE)},
		},
		{
			name: "Splicer member",
			got:  Code{mut.Fn(mut.Swappable(splicer{SUB, CALLVALUE}).With(CALLDATASIZE).Because("x"))},
			want: Code{Fn(SUB, CALLVALUE, CALLDATASIZE)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := tt.want.Compile()
			require.NoError(t, err, "Compile() of plain Code")
			got, err := tt.got.Compile()
			require.NoError(t, err, "Compile() of Code with Swappable")
			require.Equal(t, want, got, "Compile() with vs without Swappable")
		})
	}
}

// reasons returns the Reason of the Tolerance of each Mutant of c, keyed by
// its Change, with an empty string for an untolerated Mutant.
func reasons(t *testing.T, c Code) map[string][]string {
	t.Helper()
	got := make(map[string][]string)
	for _, m := range mut.Mutants(c) {
		reason := ""
		if tol, ok := m.Tolerance(); ok {
			reason = tol.Reason
		}
		got[m.Change.String()] = append(got[m.Change.String()], reason)
	}
	return got
}

func TestSwappablePairs(t *testing.T) {
	tests := []struct {
		name string
		code Code
		want map[string]string // Change -> Reason; empty for untolerated
	}{
		{
			name: "chain in Fn",
			code: Code{
				mut.Fn(
					mut.Swappable(SUB).
						With(CALLVALUE).Because("SUB and CALLVALUE").
						With(CALLDATASIZE).Because("CALLVALUE and CALLDATASIZE"),
				),
			},
			want: map[string]string{
				"swap CALLDATASIZE ↔ CALLVALUE": "CALLVALUE and CALLDATASIZE",
				"swap CALLVALUE ↔ SUB":          "SUB and CALLVALUE",
				"SUB → ADD":                     "",
				"CALLVALUE → GAS":               "",
			},
		},
		{
			name: "non-member neighbour",
			code: Code{mut.Fn(mut.Swappable(SUB).With(CALLVALUE).Because("pair"), CODESIZE)},
			want: map[string]string{
				"swap CODESIZE ↔ CALLVALUE": "",
				"swap CALLVALUE ↔ SUB":      "pair",
			},
		},
		{
			name: "plain Code",
			code: Code{
				mut.Swappable(Fn(MSTORE, PUSH(32), CODESIZE)).With(Fn(MSTORE, PUSH(64), GAS)).Because("disjoint"),
				Fn(RETURN, PUSH0, PUSH(96)),
			},
			want: map[string]string{
				"swap {CODESIZE, PUSH(0x20), MSTORE} ↔ {GAS, PUSH(0x40), MSTORE}":                                "disjoint",
				"swap {{CODESIZE, PUSH(0x20), MSTORE}, {GAS, PUSH(0x40), MSTORE}} ↔ {PUSH(0x60), PUSH0, RETURN}": "",
				"CODESIZE → GAS": "",
			},
		},
		{
			name: "Splicer member",
			code: Code{mut.Fn(mut.Swappable(splicer{SUB, CALLVALUE}).With(CALLDATASIZE).Because("pair"))},
			want: map[string]string{
				"swap CALLDATASIZE ↔ CALLVALUE": "pair",
				"swap CALLVALUE ↔ SUB":          "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := reasons(t, tt.code)
			for change, want := range tt.want {
				require.Equalf(t, []string{want}, got[change], "%T.Reason of %q", mut.Tolerance{}, change)
			}
		})
	}
}

func TestSwappableTolerances(t *testing.T) {
	c := Code{
		mut.Fn(
			mut.Swappable(SUB).
				With(CALLVALUE).Because("first").
				With(CALLDATASIZE).Because("second"),
		),
	}
	var got []string
	for _, tol := range mut.Tolerances(c) {
		got = append(got, tol.Reason)
	}
	require.Equal(t, []string{"second", "first"}, got, "mut.Tolerances() reasons, in bytecode order")
}
