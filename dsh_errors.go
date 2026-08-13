package main

import "errors"

// errDSHNotFound is returned when no dsh executable can be located.
var errDSHNotFound = errors.New("dsh executable not found")
