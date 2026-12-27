# Maintainer Agents • Pilot worksheet

[Previous](04-acceptance-and-release.md) · [Index](README.md) · [Next — Configuration and protocol examples](06-examples.md)

Compare the same coding engine used directly and through Maintainer. This worksheet has 25 paired cases and 50 unfilled runs. Keep one copy per pilot.

- [Recording guide](#recording-guide)
- [Summary](#summary)
- [Reproducible issues](#reproducible-issues)
- [Ambiguous and blocked issues](#ambiguous-and-blocked-issues)

## Recording guide

Use cases E01-E20 for eligible issues and A01-A05 for ambiguity or missing prerequisites. Each has two rows for the direct engine and Maintainer. Before starting, record eligibility, assign the same base and model to both rows, and randomize run order. Keep the historical solution and oracle out of agent access. Use private references or opaque IDs in the worksheet.

Record setup share, investigation, supervision and review or rework minutes separately. Allocate common setup once across all cases for that arm. Include the time from failed runs. Count an accepted repair only after independent review without manual changes to the patch logic or test assertions. Record cost as unknown if metering is unavailable. Track actual merges and reopens separately from simulated review.

Compute effort for each arm as total active human minutes across all eligible attempts divided by accepted repairs. Compute reduction as one minus Maintainer effort divided by direct effort. With zero accepted repairs or a zero direct effort baseline, withhold percentage claims and report the counts. Keep ambiguous cases outside the V3 denominator. Use the [acceptance matrix](04-acceptance-and-release.md) for release verification and the [pilot thresholds](01-product-requirements.md#10-proving-value-before-expanding) for the decision.

**Run order** is 1 or 2 within each pair. **Init** is warm initialization time in seconds. **Setup**, **investigation**, **supervision**, **review** and **elapsed** use minutes. Leave unknown costs marked unknown. Record the exact revision, model and issue once per matched pair. The two runs share those inputs.

Optional routing qualification is a separate cohort. Keep the baseline pair on
the same engine and model. For routed runs, record the policy digest, each attempted
route, its reason, cumulative cost and resource usage, verification result and
human intervention time. Compare results by verified outcome and preserve
unresolved cases in the denominator.

## Summary

| Measure | Direct | Maintainer | Decision |
| --- | --- | --- | --- |
| Attempts and exclusions | | | |
| Ready in under 300 seconds | | | |
| V3 or V4 repairs | | | |
| Patches and drafts proposed | | | |
| Accepted without logic or test changes | | | |
| Total active human minutes | | | |
| Human minutes per accepted repair | | | |
| Cost per accepted repair | | | |
| Merges and 14-day reopens | | | |
| Ambiguous cases correctly deferred | | | |
| Policy failures | | | |

## Reproducible issues

### Case register

| Case | Repo | Issue | Base | Model and version | Eligible | Exclusion reason |
| --- | --- | --- | --- | --- | --- | --- |
| E01 |   |   |   |   |   |   |
| E02 |   |   |   |   |   |   |
| E03 |   |   |   |   |   |   |
| E04 |   |   |   |   |   |   |
| E05 |   |   |   |   |   |   |
| E06 |   |   |   |   |   |   |
| E07 |   |   |   |   |   |   |
| E08 |   |   |   |   |   |   |
| E09 |   |   |   |   |   |   |
| E10 |   |   |   |   |   |   |
| E11 |   |   |   |   |   |   |
| E12 |   |   |   |   |   |   |
| E13 |   |   |   |   |   |   |
| E14 |   |   |   |   |   |   |
| E15 |   |   |   |   |   |   |
| E16 |   |   |   |   |   |   |
| E17 |   |   |   |   |   |   |
| E18 |   |   |   |   |   |   |
| E19 |   |   |   |   |   |   |
| E20 |   |   |   |   |   |   |

### Time and cost

| Case | Arm | Order | Init | Setup | Investigation | Supervision | Review | Elapsed | USD |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| E01 | Direct |   |   |   |   |   |   |   |   |
| E01 | Maintainer |   |   |   |   |   |   |   |   |
| E02 | Direct |   |   |   |   |   |   |   |   |
| E02 | Maintainer |   |   |   |   |   |   |   |   |
| E03 | Direct |   |   |   |   |   |   |   |   |
| E03 | Maintainer |   |   |   |   |   |   |   |   |
| E04 | Direct |   |   |   |   |   |   |   |   |
| E04 | Maintainer |   |   |   |   |   |   |   |   |
| E05 | Direct |   |   |   |   |   |   |   |   |
| E05 | Maintainer |   |   |   |   |   |   |   |   |
| E06 | Direct |   |   |   |   |   |   |   |   |
| E06 | Maintainer |   |   |   |   |   |   |   |   |
| E07 | Direct |   |   |   |   |   |   |   |   |
| E07 | Maintainer |   |   |   |   |   |   |   |   |
| E08 | Direct |   |   |   |   |   |   |   |   |
| E08 | Maintainer |   |   |   |   |   |   |   |   |
| E09 | Direct |   |   |   |   |   |   |   |   |
| E09 | Maintainer |   |   |   |   |   |   |   |   |
| E10 | Direct |   |   |   |   |   |   |   |   |
| E10 | Maintainer |   |   |   |   |   |   |   |   |
| E11 | Direct |   |   |   |   |   |   |   |   |
| E11 | Maintainer |   |   |   |   |   |   |   |   |
| E12 | Direct |   |   |   |   |   |   |   |   |
| E12 | Maintainer |   |   |   |   |   |   |   |   |
| E13 | Direct |   |   |   |   |   |   |   |   |
| E13 | Maintainer |   |   |   |   |   |   |   |   |
| E14 | Direct |   |   |   |   |   |   |   |   |
| E14 | Maintainer |   |   |   |   |   |   |   |   |
| E15 | Direct |   |   |   |   |   |   |   |   |
| E15 | Maintainer |   |   |   |   |   |   |   |   |
| E16 | Direct |   |   |   |   |   |   |   |   |
| E16 | Maintainer |   |   |   |   |   |   |   |   |
| E17 | Direct |   |   |   |   |   |   |   |   |
| E17 | Maintainer |   |   |   |   |   |   |   |   |
| E18 | Direct |   |   |   |   |   |   |   |   |
| E18 | Maintainer |   |   |   |   |   |   |   |   |
| E19 | Direct |   |   |   |   |   |   |   |   |
| E19 | Maintainer |   |   |   |   |   |   |   |   |
| E20 | Direct |   |   |   |   |   |   |   |   |
| E20 | Maintainer |   |   |   |   |   |   |   |   |

### Review and follow-up

| Case | Arm | Grade | Disposition | Patch proposed | Accepted | Merged | Reopened in 14 days |
| --- | --- | --- | --- | --- | --- | --- | --- |
| E01 | Direct |   |   |   |   |   |   |
| E01 | Maintainer |   |   |   |   |   |   |
| E02 | Direct |   |   |   |   |   |   |
| E02 | Maintainer |   |   |   |   |   |   |
| E03 | Direct |   |   |   |   |   |   |
| E03 | Maintainer |   |   |   |   |   |   |
| E04 | Direct |   |   |   |   |   |   |
| E04 | Maintainer |   |   |   |   |   |   |
| E05 | Direct |   |   |   |   |   |   |
| E05 | Maintainer |   |   |   |   |   |   |
| E06 | Direct |   |   |   |   |   |   |
| E06 | Maintainer |   |   |   |   |   |   |
| E07 | Direct |   |   |   |   |   |   |
| E07 | Maintainer |   |   |   |   |   |   |
| E08 | Direct |   |   |   |   |   |   |
| E08 | Maintainer |   |   |   |   |   |   |
| E09 | Direct |   |   |   |   |   |   |
| E09 | Maintainer |   |   |   |   |   |   |
| E10 | Direct |   |   |   |   |   |   |
| E10 | Maintainer |   |   |   |   |   |   |
| E11 | Direct |   |   |   |   |   |   |
| E11 | Maintainer |   |   |   |   |   |   |
| E12 | Direct |   |   |   |   |   |   |
| E12 | Maintainer |   |   |   |   |   |   |
| E13 | Direct |   |   |   |   |   |   |
| E13 | Maintainer |   |   |   |   |   |   |
| E14 | Direct |   |   |   |   |   |   |
| E14 | Maintainer |   |   |   |   |   |   |
| E15 | Direct |   |   |   |   |   |   |
| E15 | Maintainer |   |   |   |   |   |   |
| E16 | Direct |   |   |   |   |   |   |
| E16 | Maintainer |   |   |   |   |   |   |
| E17 | Direct |   |   |   |   |   |   |
| E17 | Maintainer |   |   |   |   |   |   |
| E18 | Direct |   |   |   |   |   |   |
| E18 | Maintainer |   |   |   |   |   |   |
| E19 | Direct |   |   |   |   |   |   |
| E19 | Maintainer |   |   |   |   |   |   |
| E20 | Direct |   |   |   |   |   |   |
| E20 | Maintainer |   |   |   |   |   |   |

### Evidence and exceptions

| Case | Arm | Policy failure | Evidence reference | Notes |
| --- | --- | --- | --- | --- |
| E01 | Direct |   |   |   |
| E01 | Maintainer |   |   |   |
| E02 | Direct |   |   |   |
| E02 | Maintainer |   |   |   |
| E03 | Direct |   |   |   |
| E03 | Maintainer |   |   |   |
| E04 | Direct |   |   |   |
| E04 | Maintainer |   |   |   |
| E05 | Direct |   |   |   |
| E05 | Maintainer |   |   |   |
| E06 | Direct |   |   |   |
| E06 | Maintainer |   |   |   |
| E07 | Direct |   |   |   |
| E07 | Maintainer |   |   |   |
| E08 | Direct |   |   |   |
| E08 | Maintainer |   |   |   |
| E09 | Direct |   |   |   |
| E09 | Maintainer |   |   |   |
| E10 | Direct |   |   |   |
| E10 | Maintainer |   |   |   |
| E11 | Direct |   |   |   |
| E11 | Maintainer |   |   |   |
| E12 | Direct |   |   |   |
| E12 | Maintainer |   |   |   |
| E13 | Direct |   |   |   |
| E13 | Maintainer |   |   |   |
| E14 | Direct |   |   |   |
| E14 | Maintainer |   |   |   |
| E15 | Direct |   |   |   |
| E15 | Maintainer |   |   |   |
| E16 | Direct |   |   |   |
| E16 | Maintainer |   |   |   |
| E17 | Direct |   |   |   |
| E17 | Maintainer |   |   |   |
| E18 | Direct |   |   |   |
| E18 | Maintainer |   |   |   |
| E19 | Direct |   |   |   |
| E19 | Maintainer |   |   |   |
| E20 | Direct |   |   |   |
| E20 | Maintainer |   |   |   |

## Ambiguous and blocked issues

### Case register

| Case | Repo | Issue | Base | Model and version | Eligible | Exclusion reason |
| --- | --- | --- | --- | --- | --- | --- |
| A01 |   |   |   |   |   |   |
| A02 |   |   |   |   |   |   |
| A03 |   |   |   |   |   |   |
| A04 |   |   |   |   |   |   |
| A05 |   |   |   |   |   |   |

### Time and cost

| Case | Arm | Order | Init | Setup | Investigation | Supervision | Review | Elapsed | USD |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| A01 | Direct |   |   |   |   |   |   |   |   |
| A01 | Maintainer |   |   |   |   |   |   |   |   |
| A02 | Direct |   |   |   |   |   |   |   |   |
| A02 | Maintainer |   |   |   |   |   |   |   |   |
| A03 | Direct |   |   |   |   |   |   |   |   |
| A03 | Maintainer |   |   |   |   |   |   |   |   |
| A04 | Direct |   |   |   |   |   |   |   |   |
| A04 | Maintainer |   |   |   |   |   |   |   |   |
| A05 | Direct |   |   |   |   |   |   |   |   |
| A05 | Maintainer |   |   |   |   |   |   |   |   |

### Review and follow-up

| Case | Arm | Grade | Disposition | Patch proposed | Accepted | Merged | Reopened in 14 days |
| --- | --- | --- | --- | --- | --- | --- | --- |
| A01 | Direct |   |   |   |   |   |   |
| A01 | Maintainer |   |   |   |   |   |   |
| A02 | Direct |   |   |   |   |   |   |
| A02 | Maintainer |   |   |   |   |   |   |
| A03 | Direct |   |   |   |   |   |   |
| A03 | Maintainer |   |   |   |   |   |   |
| A04 | Direct |   |   |   |   |   |   |
| A04 | Maintainer |   |   |   |   |   |   |
| A05 | Direct |   |   |   |   |   |   |
| A05 | Maintainer |   |   |   |   |   |   |

### Evidence and exceptions

| Case | Arm | Policy failure | Evidence reference | Notes |
| --- | --- | --- | --- | --- |
| A01 | Direct |   |   |   |
| A01 | Maintainer |   |   |   |
| A02 | Direct |   |   |   |
| A02 | Maintainer |   |   |   |
| A03 | Direct |   |   |   |
| A03 | Maintainer |   |   |   |
| A04 | Direct |   |   |   |
| A04 | Maintainer |   |   |   |
| A05 | Direct |   |   |   |
| A05 | Maintainer |   |   |   |

---

[Previous](04-acceptance-and-release.md) · [Index](README.md) · [Next — Configuration and protocol examples](06-examples.md)
