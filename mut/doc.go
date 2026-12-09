// Package mut provides mutation of [specops.Code].
//
// A [Mutant] is a copy of a Code with a single, small [types.Change], such as a
// replaced opcode, an off-by-one pushed value, or a pair of swapped arguments.
// A test that fails when run against a Mutant is said to have killed it, while
// a Mutant that passes the test has survived and therefore indicates either a
// gap in the test or a change that doesn't affect behaviour.
//
// Survival is accepted by annotating the Code with [types.Tolerate], or the
// equivalent Tolerate() method of OpCodes, [specops.PUSH], etc., or with
// [ToleratePermute], each with a reason. Annotations compile to the same
// bytecode as the Code they annotate so can be used in production code, which
// is why this package is separate from the test harness.
package mut

import "github.com/arr4n/specops"

// Protects the standard (i.e. non-dot) import of specops, which is required
// for doc links to resolve.
var _ = specops.Code{}
