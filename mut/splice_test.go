package mut_test

import (
	"fmt"
	"testing"

	"github.com/arr4n/specops/types"
	"github.com/google/go-cmp/cmp"

	. "github.com/arr4n/specops" //lint:ignore ST1001 SpecOps DSL is designed to be dot-imported

	"github.com/arr4n/specops/mut"
)

// splicer is a minimal [mut.Splicer].
type splicer []types.Bytecoder

var (
	_ mut.Splicer          = splicer{}
	_ types.BytecodeHolder = splicer{}
)

func (s splicer) Splice() []types.Bytecoder     { return s }
func (s splicer) Bytecoders() []types.Bytecoder { return s.Splice() }
func (s splicer) Bytecode() ([]byte, error)     { return nil, fmt.Errorf("call to %T.Bytecode()", s) }

func TestSplice(t *testing.T) {
	tests := []struct {
		name      string
		got, want Code
	}{
		{
			name: "outside Fn in written order",
			got:  Code{splicer{CALLVALUE, CALLDATASIZE}, ADD},
			want: Code{CALLVALUE, CALLDATASIZE, ADD},
		},
		{
			name: "inside Fn reversed individually",
			got:  Code{mut.Fn(SUB, splicer{CALLVALUE, CALLDATASIZE})},
			want: Code{Fn(SUB, CALLVALUE, CALLDATASIZE)},
		},
		{
			name: "splicing operator and first operand",
			got:  Code{mut.Fn(splicer{SUB, CALLVALUE}, CALLDATASIZE)},
			want: Code{Fn(SUB, CALLVALUE, CALLDATASIZE)},
		},
		{
			name: "recursive",
			got:  Code{mut.Fn(splicer{CALLDATACOPY, splicer{PUSH0, splicer{PUSH(1)}}}, PUSH(2))},
			want: Code{Fn(CALLDATACOPY, PUSH0, PUSH(1), PUSH(2))},
		},
		{
			name: "no splicers",
			got:  Code{mut.Fn(SUB, CALLVALUE, Fn(ADD, PUSH(1), CODESIZE))},
			want: Code{Fn(SUB, CALLVALUE, Fn(ADD, PUSH(1), CODESIZE))},
		},
		{
			name: "nested Fn is a single argument",
			got:  Code{mut.Fn(SUB, mut.Fn(splicer{ADD, PUSH(1)}, CODESIZE), CALLVALUE)},
			want: Code{Fn(SUB, Fn(ADD, PUSH(1), CODESIZE), CALLVALUE)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want, err := tt.want.Compile()
			if err != nil {
				t.Fatalf("%T.Compile() of plain Code error %v", tt.want, err)
			}
			got, err := tt.got.Compile()
			if err != nil {
				t.Fatalf("%T.Compile() of spliced Code error %v", tt.got, err)
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("%T.Compile() diff (-plain +spliced):\n%s", tt.got, diff)
			}
		})
	}
}
