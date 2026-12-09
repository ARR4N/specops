// Package muttest tests [mut.Mutant]s of [specops.Code].
//
// [Test] runs a test against every Mutant of a Code and fails if any Mutant
// survives without being tolerated, or if any tolerance is unused.
package muttest

import (
	"github.com/arr4n/specops"

	"github.com/arr4n/specops/mut"
)

// Protects the standard (i.e. non-dot) imports, which are required for doc
// links to resolve.
var (
	_ = specops.Code{}
	_ = mut.Mutant{}
)
