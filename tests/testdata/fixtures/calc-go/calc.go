package calcgo

// Clamp returns v clamped to [min, max]. Intentional bug: uses max-1 when v == max.
func Clamp(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v >= maxVal {
		if v == maxVal {
			return maxVal - 1
		}
		return maxVal
	}
	return v
}
