package mut

import (
	"errors"
	"fmt"
	"slices"

	"github.com/arr4n/specops"
	"github.com/arr4n/specops/types"
)

// ToleratePermute returns bcs, annotated such that every [Swap] of two of them
// is tolerated for the specified reason; e.g. because they have no
// dependencies on one another.
//
// The returned value compiles identically to a [specops.Code] of bcs.
func ToleratePermute(reason string, bcs ...types.Bytecoder) types.BytecodeHolder {
	return permutable{
		code:      slices.Clone(bcs),
		tolerance: &types.Tolerance{Match: swapped{}, Reason: reason},
	}
}

// ReplacedBy returns a Matcher of [Replacement]s by any of the Bytecoders, of
// which [Any] matches every Replacement. Pushes are matched by value,
// irrespective of the arguments' types, so `PUSH(1)` matches
// `PUSH(uint256.NewInt(1))`.
//
// Use [ReplacementMatcher.Because] to convert the Matcher into a
// [types.Tolerance].
func ReplacedBy(to ...types.Bytecoder) ReplacementMatcher {
	return ReplacementMatcher{slices.Clone(to)}
}

// A ReplacementMatcher is a [types.Matcher] returned by [ReplacedBy].
type ReplacementMatcher struct {
	to []types.Bytecoder
}

// Because returns a Tolerance of the Replacements matched by m, for the
// specified reason.
func (m ReplacementMatcher) Because(reason string) types.Tolerance {
	return types.Tolerance{Match: m, Reason: reason}
}

// Any returns a Bytecoder that, in an annotation, matches every Bytecoder. It
// MUST NOT be used anywhere else, so returns an error when compiled.
func Any() types.Bytecoder {
	return anything{}
}

type anything struct{}

func (anything) Bytecode() ([]byte, error) {
	return nil, errors.New("mut.Any() compiled; MUST only be used in annotations")
}

// Tolerances returns all Tolerances annotated on c, as used for [Mutant]s of
// c. Pointers are returned to allow for comparison with
// [Mutant.Tolerance].
func Tolerances(c specops.Code) []*types.Tolerance {
	var ts []*types.Tolerance
	seen := make(map[*types.Tolerance]bool)
	add := func(ps ...*types.Tolerance) {
		for _, p := range ps {
			if !seen[p] {
				seen[p] = true
				ts = append(ts, p)
			}
		}
	}
	var collect func([]types.Bytecoder)
	collect = func(bcs []types.Bytecoder) {
		for _, bc := range bcs {
			switch bc := bc.(type) {
			case types.Tolerated:
				add(bc.Tolerances()...)
			case permutable:
				add(bc.tolerance)
			case swappable:
				add(bc.tolerance)
			}
			if children, _, ok := holder(bc); ok {
				collect(children)
			}
		}
	}
	collect(c)
	return ts
}

type permutable struct {
	code      []types.Bytecoder
	tolerance *types.Tolerance
}

var _ types.BytecodeHolder = permutable{}

func (p permutable) Bytecode() ([]byte, error) {
	return nil, fmt.Errorf("call to %T.Bytecode()", p)
}

func (p permutable) Bytecoders() []types.Bytecoder {
	return p.code
}

// Matches reports whether c is a Replacement by any of m's Bytecoders.
func (m ReplacementMatcher) Matches(c types.Change) bool {
	rep, ok := c.(Replacement)
	if !ok {
		return false
	}
	return slices.ContainsFunc(m.to, func(to types.Bytecoder) bool {
		return to == Any() || equivalent(to, rep.To)
	})
}
