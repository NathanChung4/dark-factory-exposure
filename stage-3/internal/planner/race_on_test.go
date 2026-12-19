//go:build race

package planner

// The race detector slows the planner several times over, so timings taken with
// it say nothing about the service's.
const raceDetector = true
