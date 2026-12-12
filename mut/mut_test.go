package mut_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/arr4n/specops/types"
	"github.com/google/go-cmp/cmp"
	"github.com/holiman/uint256"

	. "github.com/arr4n/specops" //lint:ignore ST1001 SpecOps DSL is designed to be dot-imported

	"github.com/arr4n/specops/mut"
)

func code() Code {
	return Code{
		Fn(MSTORE, PUSH0, Fn(EQ, CALLVALUE, PUSH(42))),
		Fn(RETURN, PUSH0, PUSH(32)),
	}
}

func TestMutants(t *testing.T) {
	ref := code()
	orig, err := ref.Compile()
	if err != nil {
		t.Fatalf("%T.Compile() of reference error %v", ref, err)
	}

	var changes []string
	for _, m := range mut.Mutants(ref) {
		changes = append(changes, m.Change.String())
		mutant, err := m.Apply(ref)
		if err != nil {
			t.Fatalf("%v.Apply(<reference>) error %v", m, err)
		}

		got, err := ref.Compile()
		if err != nil {
			t.Fatalf("%T.Compile() of reference after %v.Apply() error %v", ref, m, err)
		}
		if diff := cmp.Diff(orig, got); diff != "" {
			t.Fatalf("Reference bytecode modified by %v.Apply(); diff (-want +got):\n%s", m, diff)
		}

		if bc, err := mutant.Compile(); err == nil && bytes.Equal(orig, bc) {
			t.Errorf("%v compiles to the reference bytecode", m)
		}
	}

	for _, want := range []string{
		"EQ → LT",
		"CALLVALUE → CALLDATASIZE",
		"PUSH(0x2a) → PUSH(0x2b)",
		"RETURN → REVERT",
	} {
		if !slices.Contains(changes, want) {
			t.Errorf("%T.Change values %q; missing %q", mut.Mutant{}, changes, want)
		}
	}
	// Swapping commutative operands is an equivalent mutation.
	if unwanted := "swap CALLVALUE ↔ PUSH(0x2a)"; slices.Contains(changes, unwanted) {
		t.Errorf("%T.Change values %q; contains %q", mut.Mutant{}, changes, unwanted)
	}
}

func TestApplyStructureMismatch(t *testing.T) {
	ref := annotated()
	mismatched := relabel(ref)
	for _, m := range mut.Mutants(ref) {
		parent := ref
		var inAnnotation bool
		for _, i := range m.Path {
			switch p := parent[i].(type) {
			case Code:
				parent = p
			case Reversed:
				parent = Code(p) // Path indices are in the order written
			default:
				inAnnotation = true
			}
			if inAnnotation {
				break
			}
		}
		if inAnnotation {
			continue // relabel() can't rebuild annotations
		}
		changed := []int{m.Index}
		if _, ok := m.Change.(mut.Swap); ok {
			changed = append(changed, m.Index+1)
		}
		var leaf bool
		for _, i := range changed {
			if _, ok := parent[i].(types.BytecodeHolder); !ok {
				leaf = true
			}
		}
		if !leaf {
			continue // relabel() doesn't change nesting types
		}

		if _, err := m.Apply(mismatched); err == nil {
			t.Errorf("%v.Apply(<same nesting, different element types>) got nil error; want non-nil", m)
		}
	}
}

// relabel returns a copy of c with the same nesting but every other element
// replaced with a Raw.
func relabel(c Code) Code {
	out := make(Code, len(c))
	for i, bc := range c {
		switch bc := bc.(type) {
		case Code:
			out[i] = relabel(bc)
		case Reversed:
			out[i] = Reversed(relabel(Code(bc)))
		case types.BytecodeHolder:
			out[i] = bc // annotations, with unexported types, can't be rebuilt
		default:
			out[i] = Raw{0}
		}
	}
	return out
}

// annotated returns Code with every kind of annotation.
func annotated() Code {
	return Code{
		mut.ToleratePermute("permute",
			Fn(MSTORE, PUSH(0), CALLVALUE),
			Fn(MSTORE, PUSH(32), CALLDATASIZE),
		),
		Fn(RETURN,
			PUSH(2).Tolerate(mut.ReplacedBy(PUSH(3)).Because("plus one")),
			Fn(
				ADD.Tolerate(
					mut.ReplacedBy(SUB, MUL).Because("sub or mul"),
					mut.SwappedWithNext().Because("swap"),
				),
				Fn(MLOAD, PUSH(64)),
				Fn(ISZERO, CODESIZE).Tolerate(mut.ReplacedBy(mut.Any()).Because("anything within")),
			),
		),
	}
}

func TestAnnotationsCompileIdentically(t *testing.T) {
	plain := Code{
		Code{
			Fn(MSTORE, PUSH(0), CALLVALUE),
			Fn(MSTORE, PUSH(32), CALLDATASIZE),
		},
		Fn(RETURN,
			PUSH(2),
			Fn(ADD, Fn(MLOAD, PUSH(64)), Fn(ISZERO, CODESIZE)),
		),
	}
	want, err := plain.Compile()
	if err != nil {
		t.Fatalf("%T.Compile() without annotations error %v", plain, err)
	}
	got, err := annotated().Compile()
	if err != nil {
		t.Fatalf("%T.Compile() with annotations error %v", plain, err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%T.Compile() diff (-without +with annotations):\n%s", plain, diff)
	}
}

func TestTolerances(t *testing.T) {
	ref := annotated()
	declared := make(map[*types.Tolerance]bool)
	for _, tol := range mut.Tolerances(ref) {
		declared[tol] = true
	}
	if got, want := len(declared), 5; got != want {
		t.Fatalf("len(mut.Tolerances(...)) got %d; want %d", got, want)
	}

	got := make(map[string][]string)
	for _, m := range mut.Mutants(ref) {
		reason := ""
		if tol, ok := m.Tolerance(); ok {
			if !declared[tol] {
				t.Errorf("%v.Tolerance() returned %T not in mut.Tolerances()", m, tol)
			}
			reason = tol.Reason
		}
		got[m.Change.String()] = append(got[m.Change.String()], reason)
	}

	for change, want := range map[string]string{
		"swap Fn(MSTORE, PUSH(0x0), CALLVALUE) ↔ Fn(MSTORE, PUSH(0x20), CALLDATASIZE)": "permute",
		"CALLVALUE → GAS":                  "", // group tolerance only applies to swaps within it
		"PUSH(0x2) → PUSH(0x3)":            "plus one",
		"PUSH(0x2) → PUSH(0x1)":            "",
		"ADD → SUB":                        "sub or mul",
		"ADD → MUL":                        "sub or mul",
		"ADD → DIV":                        "",
		"swap ADD ↔ Fn(MLOAD, PUSH(0x40))": "swap",
		"swap MLOAD ↔ PUSH(0x40)":          "", // swap tolerance isn't inherited
		"CODESIZE → GAS":                   "anything within",
		"ISZERO → <removed>":               "anything within",
		"MLOAD → CALLDATALOAD":             "",
	} {
		if diff := cmp.Diff([]string{want}, got[change]); diff != "" {
			t.Errorf("%T.Reason of %q diff (-want +got):\n%s", types.Tolerance{}, change, diff)
		}
	}
}

func TestReplacedBy(t *testing.T) {
	tests := []struct {
		name   string
		match  types.Matcher
		change types.Change
		want   bool
	}{
		{
			name:   "push value regardless of type",
			match:  mut.ReplacedBy(PUSH(1)),
			change: mut.Replacement{From: PUSH0, To: PUSH(*uint256.NewInt(1))},
			want:   true,
		},
		{
			name:   "PUSH0 by value",
			match:  mut.ReplacedBy(PUSH0),
			change: mut.Replacement{From: PUSH(1), To: PUSH(*uint256.NewInt(0))},
			want:   true,
		},
		{
			name:   "different push value",
			match:  mut.ReplacedBy(PUSH(1)),
			change: mut.Replacement{From: PUSH0, To: PUSH(2)},
			want:   false,
		},
		{
			name:   "same tag",
			match:  mut.ReplacedBy(PUSH(Label("x"))),
			change: mut.Replacement{From: PUSH(Label("y")), To: PUSH(Label("x"))},
			want:   true,
		},
		{
			name:   "tag kinds are irrelevant",
			match:  mut.ReplacedBy(PUSH(JUMPDEST("x"))),
			change: mut.Replacement{From: PUSH(Label("y")), To: PUSH(Label("x"))},
			want:   true,
		},
		{
			name:   "different tag",
			match:  mut.ReplacedBy(PUSH(Label("x"))),
			change: mut.Replacement{From: PUSH(Label("x")), To: PUSH(Label("y"))},
			want:   false,
		},
		{
			name:   "removal",
			match:  mut.ReplacedBy(Code{}),
			change: mut.Replacement{From: ISZERO, To: Code{}},
			want:   true,
		},
		{
			name:   "any replacement",
			match:  mut.ReplacedBy(mut.Any()),
			change: mut.Replacement{From: ADD, To: SUB},
			want:   true,
		},
		{
			name:   "not a swap",
			match:  mut.ReplacedBy(mut.Any()),
			change: mut.Swap{First: ADD, Second: SUB},
			want:   false,
		},
		{
			name:   "nothing specified",
			match:  mut.ReplacedBy(),
			change: mut.Replacement{From: ADD, To: SUB},
			want:   false,
		},
		{
			name:   "Any among others",
			match:  mut.ReplacedBy(MUL, mut.Any()),
			change: mut.Replacement{From: ADD, To: SUB},
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.match.Matches(tt.change); got != tt.want {
				t.Errorf("%T.Matches(%v) got %t; want %t", tt.match, tt.change, got, tt.want)
			}
		})
	}
}

func TestAnyDoesNotCompile(t *testing.T) {
	if _, err := (Code{mut.Any()}).Compile(); err == nil {
		t.Errorf("%T{mut.Any()}.Compile() got nil error; want non-nil", Code{})
	}
}

// userHolder is a user-defined [types.BytecodeHolder].
type userHolder Code

func (h userHolder) Bytecode() ([]byte, error)     { return Code(h).Compile() }
func (h userHolder) Bytecoders() []types.Bytecoder { return Code(h) }

func TestUserDefinedHolder(t *testing.T) {
	const reason = "in user-defined holder"
	ref := Code{
		Label("start"),
		CALLER, // allows the holder to be swapped
		userHolder{
			Fn(SSTORE, PUSH0, CALLVALUE.Tolerate(mut.ReplacedBy(mut.Any()).Because(reason))),
			Label("inner"),
		},
		Fn(MSTORE, PUSH0, PUSH(Label("start"))),
	}
	orig, err := ref.Compile()
	if err != nil {
		t.Fatalf("%T.Compile() of reference error %v", ref, err)
	}

	tols := mut.Tolerances(ref)
	if len(tols) != 1 || tols[0].Reason != reason {
		t.Fatalf("mut.Tolerances(<code with user-defined holder>) got %v; want single Tolerance with Reason %q", tols, reason)
	}

	var inHolder, toleratedInHolder, toInnerTag, rendered bool
	for _, m := range mut.Mutants(ref) {
		switch m.Change.String() {
		case `PUSH("start") → PUSH("inner")`:
			toInnerTag = true
		case `swap CALLER ↔ mut_test.userHolder{Fn(SSTORE, PUSH0, CALLVALUE), Label("inner")}`:
			rendered = true
		}
		if len(m.Path) == 0 || m.Path[0] != 2 {
			continue
		}
		inHolder = true
		if tol, ok := m.Tolerance(); ok && tol == tols[0] {
			toleratedInHolder = true
		}

		mutant, err := m.Apply(ref)
		if err != nil {
			t.Errorf("%v.Apply(<reference>) error %v", m, err)
			continue
		}
		got, err := mutant.Compile()
		if err != nil {
			continue // not viable
		}
		if bytes.Equal(got, orig) {
			t.Errorf("%v.Apply(<reference>).Compile() unchanged", m)
		}
	}
	if !inHolder {
		t.Error("No Mutants with Path through user-defined holder")
	}
	if !toleratedInHolder {
		t.Errorf("No Mutants in user-defined holder tolerated by %q", reason)
	}
	if !rendered {
		t.Error("Swap with user-defined holder not rendered with its contents")
	}
	if !toInnerTag {
		t.Error("Label in user-defined holder not used as replacement tag")
	}
}
