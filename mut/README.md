# Upstreaming to SpecOps

`mut` and [`muttest`](../muttest) are intended to move into the [SpecOps](https://github.com/arr4n/specops) repository. When they do, make the following changes. SpecOps is at `v1.0.0-alpha` so breaking changes are allowed.

## Method-style tolerances

Wrapping a `Bytecoder` with `mut.Tolerate(x, ...)` interrupts reading. Tolerances should instead be attached with a method on the `Bytecoder` itself:

```go
Fn(MUL.Tolerate(mut.ReplacedBy(DIV).Because("the multiplier is 0 or 1, and DIV by 0 returns 0")),
	Fn(SHL, ...),
	...
)
```

1. Add a one-line `Tolerate(...Tolerance) types.Bytecoder` method to each concrete `Bytecoder` in SpecOps: `OpCode`, `Inverted`, `Raw`, `Label`, `JUMPDEST`, `Code`, and the type returned by `PUSH()`. Each method delegates to the existing function-style `Tolerate()`.
2. Change `PUSH()` and `Fn()` to return concrete types instead of `types.Bytecoder` and `types.BytecodeHolder`, respectively, so that the method can be called on their results. `Fn()` returns `Code`, which makes `mut.Fn()` and the `Splicer` interface candidates for merging into `Fn()` itself.
3. Define a `Tolerator` interface and assert, at compile time, that every type in (1) implements it, e.g. `var _ Tolerator = OpCode(0)`. Third-party `Bytecoder`s can implement and assert it in the same way, or fall back to the function-style `Tolerate()`.
4. Do NOT add the method to the `types.Bytecoder` interface. The mutator never calls `Tolerate()`; it only recognises the wrapper that `Tolerate()` returns, so there is no need for every implementation to support it.

## Package layout

The methods in `types` can't call into a package that imports `types`. Move `Tolerance`, the wrapper returned by `Tolerate()`, and `Tolerate()` itself into a leaf package that `types` imports and that doesn't import `types`. This forces `Change` (and therefore `Matcher`) to refer to `Bytecoder`s without the `types` package; settle that boundary first as it shapes the rest of the API.
