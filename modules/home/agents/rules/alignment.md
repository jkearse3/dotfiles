# Alignment

What a change makes visible is the user's decision: anything a user, an API
client, an operator, or the author of another module could notice without
reading the change's code, such as data and what happens to existing rows, API
endpoints and their callers, screens, configuration, side effects, module
boundaries, invariants, and dependencies. Before building such a change, agree
it with the user as acceptance criteria, scaled to the change as the `spec`
skill describes: renaming one key takes one criterion, a new subsystem a full
spec. Changes the user already specified count as agreed, and under a handover a
spec is agreed once it leaves no question open. Internal details are yours to
decide.

An agreed spec binds the work. When building it needs a visible change no
criterion requires, would break its Boundaries, or shows that a criterion cannot
hold, stop and present the deviation with its evidence instead of working around
it; under a handover, decide it if the reasoning rules let you, amend the spec,
and list the amendment.
