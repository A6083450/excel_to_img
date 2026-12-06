//go:build !darwin || !cgo

package render

func loadSystemGlyph(_ rune, _ float64) *systemGlyph { return nil }
