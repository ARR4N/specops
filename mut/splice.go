package mut

import (
	"github.com/arr4n/specops"
	"github.com/arr4n/specops/types"
)

// A Splicer is a sequence of Bytecoders that [Fn] splices into its arguments,
// in place of the Splicer itself.
//
// Every Splicer MUST also implement [types.BytecodeHolder], with Bytecoders()
// returning Splice(), so that a Splicer in a plain [specops.Code] compiles to
// its Bytecoders in their written order.
type Splicer interface {
	Splice() []types.Bytecoder
}

// Fn is equivalent to [specops.Fn] except that every argument implementing
// [Splicer] is first replaced by the result of its Splice() method, which is
// itself spliced recursively. The spliced Bytecoders are therefore reversed
// individually, along with all other arguments, rather than as a single unit.
//
// With no Splicer arguments, Fn is identical to specops.Fn, for which it is a
// drop-in replacement. The returned Code is a single argument of any parent
// Fn, as with specops.Fn.
func Fn(bcs ...types.Bytecoder) specops.Code {
	return specops.Code(specops.Fn(splice(bcs)...).Bytecoders())
}

// splice returns a new slice of bcs, with every Splicer recursively replaced
// by its spliced Bytecoders.
func splice(bcs []types.Bytecoder) []types.Bytecoder {
	out := make([]types.Bytecoder, 0, len(bcs))
	for _, bc := range bcs {
		if s, ok := bc.(Splicer); ok {
			out = append(out, splice(s.Splice())...)
			continue
		}
		out = append(out, bc)
	}
	return out
}
