package mut

import "github.com/arr4n/specops/types"

// SwappedWithNext returns a Matcher of a [Swap] of the annotated Bytecoder with
// the next one, in the order written. Arguments of [specops.Fn] are therefore
// next to each other even though they compile in reverse order.
//
//	Fn(AND.Tolerate(mut.SwappedWithNext().Because("...")),
//		x, // swapping AND and x is tolerated
//		y,
//	)
//
// Use [SwapMatcher.Because] to convert the Matcher into a [types.Tolerance].
func SwappedWithNext() SwapMatcher {
	return SwapMatcher{}
}

// A SwapMatcher is a [types.Matcher] returned by [SwappedWithNext].
type SwapMatcher struct{}

// Matches reports whether c is a [Swap]. Only a Swap of the annotated
// Bytecoder with the next one is checked.
func (SwapMatcher) Matches(c types.Change) bool {
	_, ok := c.(Swap)
	return ok
}

// Because returns a Tolerance of the Swap matched by m, for the specified
// reason.
func (m SwapMatcher) Because(reason string) types.Tolerance {
	return types.Tolerance{Match: m, Reason: reason}
}

// withNext reports whether t was created by [SwappedWithNext].
func withNext(t *types.Tolerance) bool {
	_, ok := t.Match.(SwapMatcher)
	return ok
}

// swapped matches every [Swap].
type swapped struct{}

func (swapped) Matches(c types.Change) bool {
	_, ok := c.(Swap)
	return ok
}
