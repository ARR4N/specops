package mut_test

import (
	"testing"

	"github.com/arr4n/specops/types"
	"github.com/google/go-cmp/cmp"

	. "github.com/arr4n/specops" //lint:ignore ST1001 SpecOps DSL is designed to be dot-imported

	"github.com/arr4n/specops/mut"
)

func TestSwappedWithNext(t *testing.T) {
	next := func(reason string) types.Tolerance {
		return mut.SwappedWithNext().Because(reason)
	}

	tests := []struct {
		name string
		code Code
		want map[string]string // Change -> Reason; empty for untolerated
	}{
		{
			name: "operator and first operand",
			code: Code{Fn(SUB.Tolerate(next("x")), CALLVALUE, CALLDATASIZE)},
			want: map[string]string{
				"swap SUB ↔ CALLVALUE":          "x",
				"swap CALLVALUE ↔ CALLDATASIZE": "",
				"SUB → ADD":                     "",
			},
		},
		{
			name: "not with previous",
			code: Code{Fn(SUB, CALLVALUE.Tolerate(next("x")), CALLDATASIZE)},
			want: map[string]string{
				"swap SUB ↔ CALLVALUE":          "",
				"swap CALLVALUE ↔ CALLDATASIZE": "x",
			},
		},
		{
			name: "chain",
			code: Code{Fn(SUB.Tolerate(next("x")), CALLVALUE.Tolerate(next("y")), CALLDATASIZE)},
			want: map[string]string{
				"swap SUB ↔ CALLVALUE":          "x",
				"swap CALLVALUE ↔ CALLDATASIZE": "y",
			},
		},
		{
			name: "plain Code",
			code: Code{
				Fn(MSTORE, PUSH(32), CODESIZE).Tolerate(next("x")),
				Fn(MSTORE, PUSH(64), GAS),
				Fn(RETURN, PUSH0, PUSH(96)),
			},
			want: map[string]string{
				"swap Fn(MSTORE, PUSH(0x20), CODESIZE) ↔ Fn(MSTORE, PUSH(0x40), GAS)": "x",
				"swap Fn(MSTORE, PUSH(0x40), GAS) ↔ Fn(RETURN, PUSH0, PUSH(0x60))":    "",
				"swap MSTORE ↔ PUSH(0x20)":                                            "", // not inherited
				"CODESIZE → GAS":                                                      "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := make(map[string][]string)
			for _, m := range mut.Mutants(tt.code) {
				reason := ""
				if tol, ok := m.Tolerance(); ok {
					reason = tol.Reason
				}
				got[m.Change.String()] = append(got[m.Change.String()], reason)
			}
			for change, want := range tt.want {
				if diff := cmp.Diff([]string{want}, got[change]); diff != "" {
					t.Errorf("%T.Reason of %q diff (-want +got):\n%s", types.Tolerance{}, change, diff)
				}
			}
		})
	}
}
