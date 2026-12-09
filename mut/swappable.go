package mut

import (
	"fmt"
	"slices"

	"github.com/arr4n/specops/types"
)

// Swappable starts a sequence of Bytecoders, a, b, c…, in which each pair of
// neighbours MAY be swapped, as tolerated by its own reason:
//
//	Swappable(a).With(b).Because(reasonAB).With(c).Because(reasonBC)
//
// Every [Swap] of a pair of neighbours is tolerated, but no other [Mutant],
// including a Swap of non-neighbours. A sequence is a [types.Splicer], so its
// Bytecoders can be arguments of a [specops.Fn], such as an opcode and its
// first operand.
func Swappable(a types.Bytecoder) SwappableStart {
	return SwappableStart{[]types.Bytecoder{a}}
}

// A SwappableStart is the first Bytecoder of a sequence started by
// [Swappable].
type SwappableStart struct {
	members []types.Bytecoder
}

// With returns the next Bytecoder of the sequence, which requires a reason.
func (s SwappableStart) With(next types.Bytecoder) SwappableNext {
	return SwappableNext{
		members: append(slices.Clone(s.members), next),
	}
}

// A SwappableNext is a sequence started by [Swappable], with the reason for
// tolerating a swap of its final pair of neighbours yet to be specified.
type SwappableNext struct {
	members    []types.Bytecoder
	tolerances []*types.Tolerance
}

// Because tolerates a [Swap] of the final pair of neighbours, for the
// specified reason.
func (n SwappableNext) Because(reason string) Swappables {
	return Swappables{
		members:    n.members,
		tolerances: append(slices.Clone(n.tolerances), &types.Tolerance{Match: swapped{}, Reason: reason}),
	}
}

// Swappables is a sequence of Bytecoders started by [Swappable], with a
// tolerated [Swap] of each pair of neighbours.
type Swappables struct {
	members    []types.Bytecoder
	tolerances []*types.Tolerance // tolerances[i] is for members i and i+1
}

var _ types.Splicer = Swappables{}

// With returns the next Bytecoder of the sequence, which requires a reason.
func (s Swappables) With(next types.Bytecoder) SwappableNext {
	return SwappableNext{
		members:    append(slices.Clone(s.members), next),
		tolerances: slices.Clone(s.tolerances),
	}
}

// Splice returns the Bytecoders of the sequence, each annotated with the
// tolerances that it shares with its neighbours. A Bytecoder that is itself a
// Splicer is spliced, with the tolerances annotated on its first and last
// Bytecoders.
func (s Swappables) Splice() []types.Bytecoder {
	var out []types.Bytecoder
	for i, m := range s.members {
		parts := []types.Bytecoder{m}
		if sp, ok := m.(types.Splicer); ok {
			parts = spliceAll(sp.Splice())
		}
		if len(parts) == 0 {
			continue
		}
		parts = slices.Clone(parts)
		if i > 0 {
			parts[0] = swappable{parts[0], s.tolerances[i-1]}
		}
		if i < len(s.tolerances) {
			parts[len(parts)-1] = swappable{parts[len(parts)-1], s.tolerances[i]}
		}
		out = append(out, parts...)
	}
	return out
}

// Bytecoders returns s.Splice().
func (s Swappables) Bytecoders() []types.Bytecoder {
	return s.Splice()
}

// Bytecode always returns an error, as for any [types.BytecodeHolder].
func (s Swappables) Bytecode() ([]byte, error) {
	return nil, fmt.Errorf("call to %T.Bytecode()", s)
}

// A swappable annotates bc with the tolerance of a swap with one of its
// neighbours. A Bytecoder with two neighbours is annotated twice.
type swappable struct {
	bc        types.Bytecoder
	tolerance *types.Tolerance
}

var _ types.BytecodeHolder = swappable{}

func (s swappable) Bytecode() ([]byte, error) {
	return nil, fmt.Errorf("call to %T.Bytecode()", s)
}

func (s swappable) Bytecoders() []types.Bytecoder {
	return []types.Bytecoder{s.bc}
}

// sharedSwapTolerances returns the swap tolerances annotated on both a and b.
func sharedSwapTolerances(a, b types.Bytecoder) []*types.Tolerance {
	bs := swapTolerances(b)
	var shared []*types.Tolerance
	for _, t := range swapTolerances(a) {
		if slices.Contains(bs, t) {
			shared = append(shared, t)
		}
	}
	return shared
}

// swapTolerances returns the swap tolerances annotated on bc, looking through
// all annotations.
func swapTolerances(bc types.Bytecoder) []*types.Tolerance {
	var ts []*types.Tolerance
	for {
		switch b := bc.(type) {
		case swappable:
			ts = append(ts, b.tolerance)
			bc = b.bc
		case types.Tolerated:
			bc = b.Bytecoders()[0]
		default:
			return ts
		}
	}
}

type swapped struct{}

func (swapped) Matches(c types.Change) bool {
	_, ok := c.(Swap)
	return ok
}

// spliceAll returns a new slice of bcs, with every [types.Splicer] recursively
// replaced by its spliced Bytecoders, as by [specops.Fn].
func spliceAll(bcs []types.Bytecoder) []types.Bytecoder {
	var out []types.Bytecoder
	for _, bc := range bcs {
		if s, ok := bc.(types.Splicer); ok {
			out = append(out, spliceAll(s.Splice())...)
			continue
		}
		out = append(out, bc)
	}
	return out
}
