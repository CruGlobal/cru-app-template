// Package opstest holds tests about the repo itself, not the app: what
// bin/task check runs, what CI runs, that the commit hook is in place. The
// files that define the gate are easy to weaken by accident, so each rule is
// written twice, once in the gate file and once here, and a change to one
// without the other fails.
package opstest
