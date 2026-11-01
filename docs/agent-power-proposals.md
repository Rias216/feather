# Three proposed new powers for Feather

These are research designs, not descriptions of features Feather already has.
The aim is to give an unchanged agent more execution power while requiring less
model context. The proposed originality lies in the mechanisms described below.
This is a targeted prior-art check, not a certification of worldwide novelty.

Design constraint: computation, probes, execution traces, and intermediate
observations stay inside task-local machinery. The agent receives the requested
artifact, a verified result, or the smallest useful counterexample. Temporary
machinery can be discarded when the task ends. These proposals do not depend on
cross-session memory, accumulated profiles, or putting more history in prompts.

Feather is an unusually useful place to attempt these designs because it already
owns browser operations, native application operations, agent process lifetimes,
and a control interface that can reuse those managers. Its current checked app
flows provide preconditions, actions, observations, and timing evidence. Those
are useful building blocks, although a flow currently operates on one app and
does not provide a transaction.

## 1. Make observed outcomes directly controllable

An agent should be able to point at an observable result, specify a desired
property, and ask Feather to discover and execute the means of changing it.
Call the temporary observation-and-control object a causal lens.

For example: an agent selects a revenue chart and requests a lens for its
displayed total. Feather connects the rendered value to the response data,
filter configuration, and relevant local source or input file. In controlled
copies, it varies candidate inputs and records which interventions change the
total. The agent can then request a target behavior, such as excluding cancelled
orders, through a lens whose proposed changes are checked against the rendered
result.

The new capability is a tested relationship between an outcome and the means of
controlling it. Discovering that relationship creates both an observation and
an action interface. Local search and feedback run behind that interface;
dependency changes require revalidation during the task.

### Mechanism

A lens contains an observation program, identified resources and their versions,
a set of candidate controls, intervention results, a method for proposing a
change toward a requested outcome, and an independent outcome check. Explicit
conditions describe the settings in which the relationship has been tested.

Feather supplies a common event record around operations in `browse`,
`apphost`, and instrumented local processes. An agent proposes probes and
controlled changes. The harness executes them in suitable test environments,
keeps the observations, and builds a local control model. A changed dependency
requires revalidation before that model is reused.

The inverse can be ambiguous: several source changes might produce the same
visible result. The agent supplies the intended semantics and constraints;
Feather searches candidate changes and checks the result. An uninstrumented
dependency remains unknown. A correlation alone does not establish a control
relationship.

### Why this could be powerful

A single agent request could direct a substantial investigation and repair
without receiving every probe or application snapshot. The agent could work
with domain outcomes such as a chart total, an exported document property, or
a debugger-observed condition. The harness would perform the application
plumbing and return a checked result or a concrete unresolved ambiguity.

### Specific novelty and nearby work

[TraceCoder](https://arxiv.org/abs/2602.06875) already uses diagnostic probes and
causal analysis for code repair.
[Agent S4](https://arxiv.org/abs/2610.28601) and
[ANIS](https://arxiv.org/abs/2610.15765) already construct agent interfaces.
The proposed step is an intervention-derived, bidirectional binding between an
outcome and its controls, spanning different application surfaces. Its inverse
control loop executes locally under task-specific constraints and exposes only
decision-relevant results to the agent.

### First decisive demo

Use a local web application with a chart driven by a data file, a request filter,
and source code. Seed failures in different layers. Let an agent construct a
lens and repair a failure on unseen data. Then change a dependency during the
task and verify that the lens detects the need to revalidate.

Compare task success and total investigation cost with the same model using
ordinary tools. Count lens construction and failed experiments in the cost.
Begin with observable numeric values and local controllable inputs; general
support for arbitrary applications is a research problem.

## 2. Let agents transplant useful consequences between possible futures

An agent should be able to keep a useful effect from an otherwise unsuccessful
attempt and combine it with effects found in other attempts.

Imagine three agents trying an import-and-report workflow. One discovers the
correct parser repair but fails to configure the desktop application. Another
finds the required project setting but produces the wrong report. A third finds
the export configuration. Feather assembles the relevant effects, reconciles
their dependencies, and checks the complete workflow in a fresh environment.
Success can emerge from their combined contributions even if every complete
attempt failed.

### Mechanism

Feather records a candidate effect with its read assumptions, affected resources,
desired state change, application recipe, dependencies, and outcome check. An
effect might be a source patch, a change to an application project, or an export
setting exposed through an adapter.

A requested transplant selects the dependency closure of those effects. Feather
rechecks their assumptions against current state, translates instance-specific
references, and constructs a candidate combined execution. Integration checks
run against the combination. The selected effects are then applied through
adapters that can check resource versions and observe their actual results.

This requires an effect model: blindly replaying clicks from another branch is
insufficient. Where an operation has an ambiguous result, the adapter must
observe state before deciding what remains to be done.

### Why this could be powerful

Parallel effort would yield reusable partial achievements. Agents could search
different parts of a solution, and the harness could preserve the useful work
across failures. The same mechanism would allow a long-running task to keep
verified results while replacing unsuccessful portions of its approach.

### Specific novelty and nearby work

[Shepherd](https://arxiv.org/abs/2605.10913) already makes execution reversible
and branchable.
[Fork, Explore, Commit](https://os-for-agent.github.io/papers/AgenticOS_2026_paper_8.pdf)
describes branch contexts and a BranchFS prototype; its discussion identifies
external effects and combining multiple branches as areas for further work.
The proposed primitive composes selected, typed consequences from several
attempts and adapts them to a changed present, including application state that
requires a domain adapter.

### First decisive demo

Build the import-and-report scenario above with a local repository, copied input
data, and an application project format that can be inspected and edited.
Prepare three attempts that each achieve a necessary part but fail the full
task. Check that the combined result satisfies independently defined workflow
criteria. Introduce a conflicting dependency and verify that the composer
detects it instead of claiming success.

Feather's private Windows desktops isolate the UI; they do not isolate files,
network effects, or user permissions. This design needs real resource isolation
and effect adapters. Start with copied files, local services, and inspectable
project state. Atomic publication across arbitrary external systems is not a
property this design can assume.

## 3. Let agents program the order of cause and effect

An agent should be able to submit a causal experiment over several applications:
hold this response, restart that process, deliver a stale completion, advance a
controlled clock, and identify the smallest ordering that violates a property.
The new action surface is a program over event relationships.

For example: a browser starts an export for project A, a native application
switches to project B, and a worker finishes. The agent asks Feather to find
whether any controlled ordering can save A's export into B. Feather explores
event schedules on the actual test software and returns a short deterministic
reproducer. The agent fixes the bug and reruns the same experiment.

### Mechanism

Expose event boundaries through adapters: browser request completion, selected
process launches and exits, test-service responses, application observations,
and file publication. Identify causal dependencies and controllable queues.
An experiment specifies the events it may delay or reorder, an exploration
budget, and an observable invariant.

Feather runs candidate schedules in isolated test environments. It preserves
required causal relationships, checks the invariant, and minimizes a failing
schedule. The original software executes in each experiment. A generated
explanation is not a substitute for executing a candidate schedule.

The model receives the minimal failing event sequence, affected resource IDs,
and reproduction command. A successful bounded search reports the explored
scope, rather than asserting that every possible schedule was tested. All
search traces can remain outside model context.

### Why this could be powerful

An agent could deliberately manufacture rare races and stale-state conditions
across the browser, native UI, worker processes, and local services. It could
freeze an important boundary and inspect it, or execute many causal variations
without personally navigating every run. This gives the agent experimental
control over behavior that normal sequential tool use barely exposes.

### Specific novelty and nearby work

[CHESS](https://www.microsoft.com/en-us/research/publication/chess-a-systematic-testing-tool-for-concurrent-software/)
already explores concurrent schedules and produces reproducible failures.
[rr](https://rr-project.org/) already provides deterministic replay and reverse
debugging for supported Linux workloads. The proposed mechanism is an
agent-addressable experiment language over heterogeneous application boundaries,
with task-selected causal events and automatic reduction to a small result.
Its originality would need evaluation against distributed testing systems as
well as agent harnesses.

### First decisive demo

Build the export scenario with a local browser app, native project selector,
and export worker. Provide adapters for project-change acknowledgement, worker
completion, and output publication. Seed a stale-project bug. The experiment
must find and minimize an event order that triggers the bug and replay it after
the fix to check the actual result.

Feather's current UI isolation does not virtualize arbitrary native clocks,
thread scheduling, or remote service behavior. The prototype must identify
exactly which boundaries it controls. Additional instrumentation or a VM would
be needed for broader control. Unsupported boundaries remain explicit unknowns.

## Recommendation

The second proposal has the clearest architectural gap and the most striking
success criterion: finish a task by composing independently useful consequences
from attempts that all failed as wholes. The first makes domain outcomes easier
to control. The third opens a larger space of executable causal experiments.

All three should expose structured artifacts through Feather's control and
helper interfaces. Their value depends on the environment features the harness
can actually observe and mediate. Intermediate execution stays local to the
task, and observations are reduced before they enter an agent's context.

## Current repository grounding

- `internal/control/control.go`: authenticated loopback tool transport.
- `internal/control/mcp.go`: stdio exposure of the current control catalog.
- `internal/gui/voice_control.go`: existing tools reuse workspace, browser,
  application, and repository managers. This access is currently associated
  with the voice controller; general agent access would need its own scoped
  lifecycle.
- `internal/browse/manager.go`: browser requests and per-run instance ownership.
- `internal/apphost/flow.go`: bounded checked sequences on a single application,
  including fresh observation after a stopped flow.
- `internal/core/pane.go`: process generations and per-pane environment setup.
- `docs/app-lab-flows.md`: current flow semantics and their limits.
- `README.md`: private desktop behavior and its shared filesystem/network scope.
