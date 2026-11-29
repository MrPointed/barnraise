//go:build !unix

package main

import "time"

var daemonStarted = time.Now()

// killGroup is nil where there are no process groups: nothing is swept.
var killGroup func(pid int) error
