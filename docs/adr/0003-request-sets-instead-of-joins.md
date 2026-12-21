# Request Sets work around the lack of joins in Logs Insights

Status: accepted (2026-12-12)

Endpoint information (method plus route name) exists only in Gateway entries, and the services can't easily add it to Application logs. Logs Insights can't join one Log Source with another. To go from "failing Requests on Endpoint X" to "the Application logs of those Requests", the tool runs two queries:

1. It collects the matching request ids into a **Request Set**, which appears as its own Trail step.
2. It runs the next query with `filter <request_id paths> in [...]`.

Request Sets are capped (200 most recent by default, configurable), and the UI shows "showing N of M" whenever the cap cuts results.

We rejected building Endpoints from the Access log `uri` with the IDs stripped out. Insights has no regex replace, so the tool would have to clean up results itself, and it would break on any URL shape we didn't foresee. We also rejected adding the route to the application's log context, because that isn't feasible right now. The cap means a step can sometimes leave Requests out. The UI states this explicitly instead of hiding it.
