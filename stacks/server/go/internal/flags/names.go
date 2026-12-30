package flags

// Every flag the app reads, in one place. To add one:
//
//  1. Create it in the flag service: `cru application flags create <name>
//     -n <app> --description "..."`. It starts off everywhere.
//  2. Name it here.
//  3. Read it where the new work starts (see internal/web/flags.go), and
//     make the code behave with the flag off.
//  4. Test both sides with internal/flags/flagsfake.
//
// When the work has launched everywhere, delete the flag's reads, its name
// here and then the flag itself.
const (
	// ExampleTaskSummary shows how many tasks are still open on the home
	// page. It is the example flag: copy its shape, then delete it.
	ExampleTaskSummary Name = "example_task_summary"
)
