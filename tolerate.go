package specops

import "github.com/arr4n/specops/types"

// Tolerate is equivalent to [types.Tolerate](c, ts...).
func (c Code) Tolerate(ts ...types.Tolerance) types.Tolerated {
	return types.Tolerate(c, ts...)
}

// Tolerate is equivalent to [types.Tolerate](r, ts...).
func (r Reversed) Tolerate(ts ...types.Tolerance) types.Tolerated {
	return types.Tolerate(r, ts...)
}

// Tolerate is equivalent to [types.Tolerate](p, ts...).
func (p Pusher) Tolerate(ts ...types.Tolerance) types.Tolerated {
	return types.Tolerate(p, ts...)
}

// Tolerate is equivalent to [types.Tolerate](i, ts...).
func (i Inverted) Tolerate(ts ...types.Tolerance) types.Tolerated {
	return types.Tolerate(i, ts...)
}

// Tolerate is equivalent to [types.Tolerate](r, ts...).
func (r Raw) Tolerate(ts ...types.Tolerance) types.Tolerated {
	return types.Tolerate(r, ts...)
}
