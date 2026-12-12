package mut

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/holiman/uint256"

	"github.com/arr4n/specops"
	"github.com/arr4n/specops/stack"
	"github.com/arr4n/specops/types"
)

// A Mutant is a single change to a [specops.Code]. It is created from a
// reference Code but can be applied to any Code with the same structure, such
// as Code built by the same function with different arguments.
type Mutant struct {
	// Path is the sequence of indices, from the root Code, of the nested
	// [types.BytecodeHolder] that holds the change. Indices into a
	// [specops.Reversed] are in the order written, not compiled.
	Path []int
	// Index is the index, within the BytecodeHolder at Path, of the change. For
	// a [Swap], it is the index of [Swap.First].
	Index int
	// Change is the change to the reference Code.
	Change types.Change
	// Context is the reference Code at Path, or its closest [specops.Code]
	// ancestor if Path ends at a [types.Tolerated] annotation.
	Context string

	mutate     func([]types.Bytecoder) error
	tolerances []*types.Tolerance
}

// A Replacement is a [types.Change] that replaces From with To.
type Replacement struct {
	From, To types.Bytecoder
}

// A Swap is a [types.Change] that swaps adjacent elements, First and Second.
type Swap struct {
	First, Second types.Bytecoder
}

// String returns a human-readable representation of r.
func (r Replacement) String() string {
	return fmt.Sprintf("%s → %s", render(r.From), render(r.To))
}

// String returns a human-readable representation of s.
func (s Swap) String() string {
	return fmt.Sprintf("swap %s ↔ %s", render(s.First), render(s.Second))
}

// String returns a human-readable description of the Mutant, with a long
// Context truncated.
func (m Mutant) String() string {
	const maxContext = 200
	ctx := m.Context
	if len(ctx) > maxContext {
		ctx = ctx[:maxContext] + "…"
	}
	return fmt.Sprintf("%v[%d]: %v in %s", m.Path, m.Index, m.Change, ctx)
}

// Apply returns a copy of c with the change applied. c is not modified. An
// error is returned if c's structure differs from that of the reference Code.
func (m Mutant) Apply(c specops.Code) (specops.Code, error) {
	out, err := apply(c, m.Path, m.mutate)
	if err != nil {
		return nil, err
	}
	return specops.Code(out), nil
}

// Tolerance returns the first [types.Tolerance], annotated on the reference
// Code, that matches m.Change.
func (m Mutant) Tolerance() (*types.Tolerance, bool) {
	for _, t := range m.tolerances {
		if t.Match != nil && t.Match.Matches(m.Change) {
			return t, true
		}
	}
	return nil, false
}

func apply(bcs []types.Bytecoder, path []int, mutate func([]types.Bytecoder) error) ([]types.Bytecoder, error) {
	out := slices.Clone(bcs)
	if len(path) == 0 {
		return out, mutate(out)
	}
	i := path[0]
	if i >= len(bcs) {
		return nil, fmt.Errorf("path index %d out of range for length %d", i, len(bcs))
	}
	children, rebuild, ok := holder(bcs[i])
	if !ok {
		return nil, fmt.Errorf("path index %d is %T, not a nesting type", i, bcs[i])
	}
	mutated, err := apply(children, path[1:], mutate)
	if err != nil {
		return nil, err
	}
	out[i] = rebuild(mutated)
	return out, nil
}

// holder returns the Bytecoders held by bc, and a function to rebuild a
// Bytecoder from modified Bytecoders. Every [types.BytecodeHolder] is
// supported, as [specops.Code.Compile] expands them all.
func holder(bc types.Bytecoder) (_ []types.Bytecoder, rebuild func([]types.Bytecoder) types.Bytecoder, _ bool) {
	switch bc := bc.(type) {
	case specops.Code:
		return bc, func(bcs []types.Bytecoder) types.Bytecoder { return specops.Code(bcs) }, true
	case specops.Reversed:
		return bc, func(bcs []types.Bytecoder) types.Bytecoder { return specops.Reversed(bcs) }, true
	case specops.Pusher:
		// A Pusher can't be rebuilt but a Code of its contents compiles
		// identically.
		return bc.Bytecoders(), func(bcs []types.Bytecoder) types.Bytecoder {
			return specops.Code(bcs)
		}, true
	case types.Tolerated:
		return bc.Bytecoders(), func(bcs []types.Bytecoder) types.Bytecoder {
			ts := make([]types.Tolerance, len(bc.Tolerances()))
			for i, t := range bc.Tolerances() {
				ts[i] = *t
			}
			return types.Tolerate(bcs[0], ts...)
		}, true
	case permutable:
		return bc.code, func(bcs []types.Bytecoder) types.Bytecoder {
			return permutable{bcs, bc.tolerance}
		}, true
	case types.BytecodeHolder:
		// MUST be the last case as all of the above are also BytecodeHolders.
		// A user-defined type can't be rebuilt but, as with a Pusher, a Code
		// of its contents compiles identically.
		return bc.Bytecoders(), func(bcs []types.Bytecoder) types.Bytecoder {
			return specops.Code(bcs)
		}, true
	}
	return nil, nil, false
}

// Mutants returns all Mutants of c. A Mutant MAY fail to compile, e.g. if it
// violates a [stack.ExpectDepth] assertion.
//
// Mutants descends into every [types.BytecodeHolder], including user-defined
// ones. Elements are replaced if they are a [types.OpCode], a
// [specops.Inverted], a [types.StackPusher], a non-empty [specops.Raw], or a
// PUSH of a [specops.JUMPDEST] or [specops.Label]. Any adjacent elements of
// the same holder MAY be swapped. All other elements, including user-defined
// Bytecoders that aren't BytecodeHolders, are compiled but never replaced.
func Mutants(c specops.Code) []Mutant {
	g := &generator{
		tags: make(map[string]func(string) types.Bytecoder),
	}
	g.collectTags(c)
	g.walk(c, nil, render(c), nil, nil, false)
	return g.mutants
}

type generator struct {
	tags    map[string]func(string) types.Bytecoder // tag name -> PUSH() of same kind
	mutants []Mutant
}

func (g *generator) collectTags(bcs []types.Bytecoder) {
	for _, bc := range bcs {
		if children, _, ok := holder(bc); ok {
			g.collectTags(children)
			continue
		}
		switch bc := bc.(type) {
		case specops.JUMPDEST:
			g.tags[string(bc)] = func(s string) types.Bytecoder { return specops.PUSH(specops.JUMPDEST(s)) }
		case specops.Label:
			g.tags[string(bc)] = func(s string) types.Bytecoder { return specops.PUSH(specops.Label(s)) }
		}
	}
}

// walk adds Mutants of bcs, found at path, to g. Every Mutant is tolerated by
// any of inScope, and swaps are also tolerated by any of the swapped elements'
// own tolerances and by the group's, if non-nil. A tolerance of a swap with the
// next element only applies to the first of the swapped elements. If reversed
// is true then bcs are the arguments of [specops.Fn], in the order written.
func (g *generator) walk(bcs []types.Bytecoder, path []int, ctx string, inScope []*types.Tolerance, group *types.Tolerance, reversed bool) {
	add := func(i int, change types.Change, tolerances []*types.Tolerance, mutate func([]types.Bytecoder) error) {
		g.mutants = append(g.mutants, Mutant{
			Path:       slices.Clone(path),
			Index:      i,
			Change:     change,
			Context:    ctx,
			mutate:     mutate,
			tolerances: tolerances,
		})
	}

	for i, bc := range bcs {
		childPath := append(slices.Clone(path), i)
		switch bc := bc.(type) {
		case specops.Code:
			g.walk(bc, childPath, render(bc), inScope, nil, false)
			continue
		case specops.Reversed:
			g.walk(bc, childPath, render(bc), inScope, nil, true)
			continue
		case specops.Pusher:
			g.walk(bc.Bytecoders(), childPath, ctx, inScope, nil, false)
			continue
		case types.Tolerated:
			// A swap with the next element is only tolerated at this level,
			// not for anything within bc.
			inner := slices.DeleteFunc(bc.Tolerances(), withNext)
			g.walk(bc.Bytecoders(), childPath, ctx, slices.Concat(inScope, inner), nil, false)
			continue
		case permutable:
			g.walk(bc.code, childPath, render(bc), inScope, bc.tolerance, false)
			continue
		case types.BytecodeHolder:
			// MUST be the last case as all of the above are also
			// BytecodeHolders.
			g.walk(bc.Bytecoders(), childPath, render(bc), inScope, nil, false)
			continue
		}
		for _, r := range g.replacements(bc) {
			add(i, Replacement{From: bc, To: r.to}, inScope, replaceAt(i, bc, r.replace))
		}
	}

	for i := range len(bcs) - 1 {
		a, b := bcs[i], bcs[i+1]
		if !swapCandidate(a) || !swapCandidate(b) || commutativeOperands(bcs, i, reversed) {
			continue
		}
		ts := slices.Concat(inScope, ownTolerances(a), slices.DeleteFunc(ownTolerances(b), withNext))
		if group != nil {
			ts = append(ts, group)
		}
		wantTypes := [2]reflect.Type{reflect.TypeOf(a), reflect.TypeOf(b)}
		add(i, Swap{First: a, Second: b}, ts, func(bcs []types.Bytecoder) error {
			if i+1 >= len(bcs) {
				return fmt.Errorf("swap index %d out of range for length %d", i, len(bcs))
			}
			for j, want := range wantTypes {
				if got := reflect.TypeOf(bcs[i+j]); got != want {
					return fmt.Errorf("swap index %d is %v; want %v", i+j, got, want)
				}
			}
			bcs[i], bcs[i+1] = bcs[i+1], bcs[i]
			return nil
		})
	}
}

// ownTolerances returns the tolerances annotated on bc by [types.Tolerate], looking
// through all annotations.
func ownTolerances(bc types.Bytecoder) []*types.Tolerance {
	var ts []*types.Tolerance
	for {
		switch b := bc.(type) {
		case types.Tolerated:
			ts = append(ts, b.Tolerances()...)
			bc = b.Bytecoders()[0]
		default:
			return ts
		}
	}
}

// replaceAt returns a function that replaces the element at index i, which
// MUST be of the same kind as the reference element, ref.
func replaceAt(i int, ref types.Bytecoder, replace func(types.Bytecoder) (types.Bytecoder, error)) func([]types.Bytecoder) error {
	return func(bcs []types.Bytecoder) error {
		if i >= len(bcs) {
			return fmt.Errorf("index %d out of range for length %d", i, len(bcs))
		}
		if got, want := reflect.TypeOf(bcs[i]), reflect.TypeOf(ref); got != want {
			return fmt.Errorf("index %d is %v; want %v", i, got, want)
		}
		r, err := replace(bcs[i])
		if err != nil {
			return err
		}
		bcs[i] = r
		return nil
	}
}

// unwrap returns the Bytecoder pushed by a [specops.Pusher] or annotated by
// [types.Tolerate], or bc itself if it isn't either.
func unwrap(bc types.Bytecoder) types.Bytecoder {
	for {
		switch b := bc.(type) {
		case specops.Pusher:
			bc = b.Bytecoders()[0]
		case types.Tolerated:
			bc = b.Bytecoders()[0]
		default:
			return bc
		}
	}
}

// swapCandidate reports whether bc results in bytecode; i.e. it isn't a
// compiler directive or a jump destination.
func swapCandidate(bc types.Bytecoder) bool {
	switch unwrap(bc).(type) {
	case specops.JUMPDEST, specops.Label, stack.ExpectDepth, stack.SetDepth:
		return false
	}
	return true
}

// commutativeOperands reports whether bcs[i] and bcs[i+1] are the operands of
// a commutative opcode, in which case swapping them is an equivalent mutation.
// If reversed is true then bcs are the arguments of [specops.Fn], in the order
// written, otherwise they are in bytecode order.
func commutativeOperands(bcs []types.Bytecoder, i int, reversed bool) bool {
	opIdx, operandIdx := 2, 0
	if reversed {
		opIdx, operandIdx = 0, 1
	}
	if len(bcs) != 3 || i != operandIdx {
		return false
	}
	op, ok := unwrap(bcs[opIdx]).(types.OpCode)
	if !ok {
		return false
	}
	switch vm.OpCode(op) {
	case vm.ADD, vm.MUL, vm.AND, vm.OR, vm.XOR, vm.EQ:
		return true
	}
	return false
}

type replacement struct {
	to      types.Bytecoder // as applied to the reference element
	replace func(types.Bytecoder) (types.Bytecoder, error)
}

// constant returns a replacement that ignores the element being replaced,
// other than checking that it is equal to the reference. Only comparable
// kinds are supported, to avoid a panic from ==.
func constant(ref, with types.Bytecoder) replacement {
	return replacement{
		to: with,
		replace: func(bc types.Bytecoder) (types.Bytecoder, error) {
			for _, x := range []types.Bytecoder{bc, ref} {
				if !comparableKind(x) {
					return nil, fmt.Errorf("constant replacement of non-comparable %T", x)
				}
			}
			if bc != ref {
				return nil, fmt.Errorf("replacing %s; want %s", render(bc), render(ref))
			}
			return with, nil
		},
	}
}

// comparableKind reports whether bc is of a kind supported by [constant].
func comparableKind(bc types.Bytecoder) bool {
	switch bc.(type) {
	case types.OpCode, specops.Inverted:
		return true
	}
	_, ok := pushedTag(bc)
	return ok
}

// opcodeGroups are sets of opcodes, each with the same number of stack inputs
// and outputs, that are substituted for one another.
var opcodeGroups = [][]vm.OpCode{
	{vm.ADD, vm.SUB, vm.MUL, vm.DIV, vm.MOD},
	{vm.LT, vm.GT, vm.SLT, vm.SGT, vm.EQ},
	{vm.AND, vm.OR, vm.XOR},
	{vm.SHL, vm.SHR, vm.SAR, vm.BYTE},
	{vm.ISZERO, vm.NOT},
	{vm.CALLDATALOAD, vm.MLOAD},
	{vm.CALLVALUE, vm.CALLDATASIZE, vm.CODESIZE, vm.RETURNDATASIZE, vm.MSIZE, vm.GAS},
	{vm.CODECOPY, vm.CALLDATACOPY, vm.RETURNDATACOPY, vm.MCOPY},
	{vm.MSTORE, vm.MSTORE8},
	{vm.RETURN, vm.REVERT},
}

func (g *generator) replacements(ref types.Bytecoder) []replacement {
	switch bc := ref.(type) {
	case types.OpCode:
		return opcodeReplacements(bc)

	case specops.Inverted:
		var rs []replacement
		for _, op := range adjacentStackOps(vm.OpCode(bc)) {
			rs = append(rs, constant(bc, specops.Inverted(op)))
		}
		return rs

	case types.StackPusher:
		return pushReplacements(ref)

	case specops.Raw:
		if len(bc) == 0 {
			return nil
		}
		inc := func(bc types.Bytecoder) (types.Bytecoder, error) {
			r := slices.Clone(bc.(specops.Raw))
			if len(r) == 0 {
				return nil, fmt.Errorf("empty %T", r)
			}
			r[0]++
			return r, nil
		}
		to, _ := inc(bc)
		return []replacement{{to: to, replace: inc}}
	}

	if tag, ok := pushedTag(ref); ok {
		var rs []replacement
		for _, other := range sortedKeys(g.tags) {
			if other != tag {
				rs = append(rs, constant(ref, g.tags[other](other)))
			}
		}
		return rs
	}
	return nil
}

func opcodeReplacements(op types.OpCode) []replacement {
	var rs []replacement
	with := func(r types.Bytecoder) {
		rs = append(rs, constant(op, r))
	}

	o := vm.OpCode(op)
	for _, grp := range opcodeGroups {
		if !slices.Contains(grp, o) {
			continue
		}
		for _, r := range grp {
			if r != o {
				with(types.OpCode(r))
			}
		}
	}

	switch o {
	case vm.ISZERO, vm.NOT:
		with(specops.Code{})
	case vm.PUSH0:
		with(specops.PUSH(1))
	case vm.JUMPI:
		with(specops.Code{specops.POP, specops.POP})                 // never jump
		with(specops.Code{specops.SWAP1, specops.POP, specops.JUMP}) // always jump
	}
	for _, r := range adjacentStackOps(o) {
		with(types.OpCode(r))
	}
	return rs
}

// adjacentStackOps returns the DUP or SWAP opcodes with indices one less and
// one more than op, if they exist.
func adjacentStackOps(op vm.OpCode) []vm.OpCode {
	var lo, hi vm.OpCode
	switch {
	case op >= vm.DUP1 && op <= vm.DUP16:
		lo, hi = vm.DUP1, vm.DUP16
	case op >= vm.SWAP1 && op <= vm.SWAP16:
		lo, hi = vm.SWAP1, vm.SWAP16
	default:
		return nil
	}
	var ops []vm.OpCode
	if op > lo {
		ops = append(ops, op-1)
	}
	if op < hi {
		ops = append(ops, op+1)
	}
	return ops
}

func pushReplacements(ref types.Bytecoder) []replacement {
	delta := func(f func(x *uint256.Int) *uint256.Int) replacement {
		replace := func(bc types.Bytecoder) (types.Bytecoder, error) {
			p, ok := bc.(types.StackPusher)
			if !ok {
				return nil, fmt.Errorf("%T is not a %T", bc, types.StackPusher(nil))
			}
			return specops.PUSH(*f(new(uint256.Int).SetBytes(p.ToPush()))), nil
		}
		to, _ := replace(ref)
		return replacement{to: to, replace: replace}
	}
	one := uint256.NewInt(1)

	return []replacement{
		delta(func(x *uint256.Int) *uint256.Int { return x.Add(x, one) }),
		delta(func(x *uint256.Int) *uint256.Int { return x.Sub(x, one) }),
		delta(func(x *uint256.Int) *uint256.Int { return x.Clear() }),
	}
}

// pushedTag returns the tag pushed by bc if it was returned by [specops.PUSH]
// with a JUMPDEST, Label, or string. The type is unexported so is identified
// with reflection.
func pushedTag(bc types.Bytecoder) (string, bool) {
	t := reflect.TypeOf(bc)
	if t.PkgPath() != reflect.TypeOf(specops.Code{}).PkgPath() || t.Name() != "pushTag" || t.Kind() != reflect.String {
		return "", false
	}
	return reflect.ValueOf(bc).String(), true
}

// pushedValue returns the value pushed by bc, if it is a [types.StackPusher]
// or PUSH0.
func pushedValue(bc types.Bytecoder) (*uint256.Int, bool) {
	switch bc := bc.(type) {
	case types.StackPusher:
		return new(uint256.Int).SetBytes(bc.ToPush()), true
	case types.OpCode:
		if vm.OpCode(bc) == vm.PUSH0 {
			return new(uint256.Int), true
		}
	}
	return nil, false
}

// equivalent reports whether a and b are the same, with pushes compared by
// value, irrespective of their types.
func equivalent(a, b types.Bytecoder) bool {
	a, b = unwrap(a), unwrap(b)
	if x, ok := pushedValue(a); ok {
		y, ok := pushedValue(b)
		return ok && x.Eq(y)
	}
	if x, ok := pushedTag(a); ok {
		y, ok := pushedTag(b)
		return ok && x == y
	}
	x, xOK := compiledOrder(a)
	y, yOK := compiledOrder(b)
	if xOK || yOK {
		return xOK && yOK && slices.EqualFunc(x, y, equivalent)
	}
	return reflect.DeepEqual(a, b)
}

// compiledOrder returns the Bytecoders of a [specops.Code] or
// [specops.Reversed], in the order in which they compile.
func compiledOrder(bc types.Bytecoder) ([]types.Bytecoder, bool) {
	switch bc := bc.(type) {
	case specops.Code:
		return bc, true
	case specops.Reversed:
		return bc.Bytecoders(), true
	}
	return nil, false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// render returns a human-readable representation of bc. A [specops.Reversed] is
// rendered as the call to [specops.Fn] that returned it.
func render(bc types.Bytecoder) string {
	switch bc := bc.(type) {
	case specops.Code:
		if len(bc) == 0 {
			return "<removed>"
		}
		parts := make([]string, len(bc))
		for i, b := range bc {
			parts[i] = render(b)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case specops.Pusher:
		return render(bc.Bytecoders()[0])
	case types.Tolerated:
		return render(bc.Bytecoders()[0])
	case specops.Reversed:
		parts := make([]string, len(bc))
		for i, b := range bc {
			parts[i] = render(b)
		}
		return "Fn(" + strings.Join(parts, ", ") + ")"
	case anything:
		return "Any()"
	case permutable:
		return render(specops.Code(bc.code))
	case types.OpCode:
		return bc.String()
	case specops.Inverted:
		return fmt.Sprintf("Inverted(%v)", vm.OpCode(bc))
	case types.StackPusher:
		return fmt.Sprintf("PUSH(%#x)", new(uint256.Int).SetBytes(bc.ToPush()))
	case specops.JUMPDEST:
		return fmt.Sprintf("JUMPDEST(%q)", string(bc))
	case specops.Label:
		return fmt.Sprintf("Label(%q)", string(bc))
	case specops.Raw:
		if len(bc) == 0 {
			return "Raw{}"
		}
		return fmt.Sprintf("Raw{%#02x, …} (%d bytes)", bc[0], len(bc))
	case stack.ExpectDepth:
		return fmt.Sprintf("ExpectDepth(%d)", bc)
	case stack.SetDepth:
		return fmt.Sprintf("SetDepth(%d)", bc)
	case types.BytecodeHolder:
		// MUST be the last holder case as all of the above holders are also
		// BytecodeHolders.
		parts := make([]string, len(bc.Bytecoders()))
		for i, b := range bc.Bytecoders() {
			parts[i] = render(b)
		}
		return fmt.Sprintf("%T{%s}", bc, strings.Join(parts, ", "))
	}
	if tag, ok := pushedTag(bc); ok {
		return fmt.Sprintf("PUSH(%q)", tag)
	}
	return fmt.Sprintf("%T", bc)
}
