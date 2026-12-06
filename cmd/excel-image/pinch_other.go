//go:build !darwin || !cgo

package main

func monitorPreviewPinch(_ *model) func() { return func() {} }
