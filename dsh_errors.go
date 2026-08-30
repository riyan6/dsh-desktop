package main

import "errors"

// errDSHNotFound is returned when no dsh executable can be located.
var errDSHNotFound = errors.New("dsh executable not found")

// errConfigUnavailable is returned when the settings store has no backing
// file (e.g. the user config directory could not be resolved).
var errConfigUnavailable = errors.New("settings file is unavailable")
