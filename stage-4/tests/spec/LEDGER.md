# Stage 4 requirements ledger

342 requirements, each with the sentence it comes from: 133 of the stage 1 specification, §1 to
§14, 90 of stage 2, 57 of stage 3 and 62 of stage 4. All but two have a check here; those two say
why not. Section `1.3` is rule 3 of §1. All checks of stages 1 to 3 run against this service too.

Rows that a later stage restates, whose checks follow the later text:
- 11 and 181, rule 4: row 245, and from stage 4 without accepted exposures.
- 12, 88 and 92, opening and fix-by days: by moment, and by the severity of the day read (rows 299 to
  309). `test_s09_exposures` still holds, because without amendments or late scans nothing moves.
- 28, `stale_time`: still the rule for all but scans, which may be 14 days late (rows 310 to 314).
- 94 and 259, `overdue`, and 108, the weight: not while the exposure is accepted (rows 330, 331).
- 254 and 255, a past day: "as it is known now". `test_every_day_is_shown_as_it_was_shown_then` now
  plays without late scans and `since`, and `test_s43_known` with them.

Run everything against a container built from a commit: `stage-4/tests/spec/run.sh [commit]`.
The whole quarters take most of the time; `run.sh HEAD -k "not quarter"` leaves them out.
The quarters print their scores after the run, the export and import of
54,000 scans their times.
Or against a service that is already up, with `CONTAINER` naming the container the restart
checks may kill:

```
BASE_URL=http://127.0.0.1:<port> CONTAINER=<name> python -m pytest -q stage-4/tests/spec
```

Every check goes through `support.Service`, which holds each answer to the 1 s limit of §2
(10 s for reset and import) and each refusal to the error shape of §4. `model.py` is an
independent model of exposures, weights, slots, yanks, freezes, requirements, the rules of a plan,
accepted risk and every earlier day as known on any later one, worked out anew from the moments of
the accepted requests, and `versions.py` an independent implementation of the four version orders. The upgrade checks build
the services of stages 1 to 3 from the folders beside this stage's; the browser checks need Playwright's
Chromium. The run ends with its slowest request.

| # | § | Requirement | Covered by |
|---|---|---|---|
| 1 | 1 | Only the HTTP API is required. | not checkable over HTTP: scope statement |
| 2 | 1 | The following apply to all operations, including concurrent requests and retries | `test_s12_retries::test_reads_never_see_half_a_scan`<br>`test_s12_retries::test_fifty_rivals_one_wins` |
| 3 | 1.1 | What a deployment runs is what its latest scan reported. | `test_s06_bodies::test_scan_replaces_the_list`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 4 | 1.1 | Nothing else changes it. | `test_s10_plans::test_a_plan_changes_nothing_but_the_day`<br>`test_s12_retries::test_a_repeated_scan_does_not_undo_a_later_one` |
| 5 | 1.2 | A deployment is exposed to an advisory exactly while it runs the advisory's package at a version inside one of the advisory's ranges. | `test_s09_exposures::test_ranges`<br>`test_s09_exposures::test_only_the_advisorys_package_counts`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 6 | 1.3 | A plan upgrades only deployments whose windows include the plan's day | `test_s10_plans::test_windows`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 7 | 1.3 | only packages the deployment runs | `test_s10_plans::test_random_fleets_match_the_model` |
| 8 | 1.3 | only to a released version newer than the one it runs | `test_s10_plans::test_an_upgrade_that_closes_the_exposure`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 9 | 1.3 | It makes at most `slots` upgrades | `test_s10_plans::test_slots`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 10 | 1.3 | at most one per deployment and package | `test_s10_plans::test_several_advisories_on_one_package`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 11 | 1.4 | A plan makes fewer than `slots` upgrades only when no further upgrade allowed by 3 would close an open exposure. | `test_s10_plans::test_rule_4_holds_even_if_the_upgrade_opens_another`<br>`test_s10_plans::test_an_upgrade_that_closes_the_exposure`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 12 | 1.5 | An exposure's fix-by day is set when the exposure opens and never changes. | `test_s09_exposures::test_a_change_of_version_keeps_the_exposure`<br>`test_s09_exposures::test_a_change_moves_the_weight_not_the_fix_by` |
| 13 | 1 | Days are integers and all arithmetic is exact. | `test_s06_bodies::test_large_days_are_exact`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 14 | 2 | Deliver an HTTP service, a `Dockerfile` and a `RUN.md` with a command that builds and starts the service without manual setup. | run.sh (builds and starts the committed folder) |
| 15 | 2 | the resulting image is started with `-e PORT=<port>` and a port mapping | run.sh |
| 16 | 2 | Runtime networking has no outbound access. | not covered here: the harness's isolated mode runs it without a network |
| 17 | 2 | CPU 2 vCPU; Memory 3 GiB | run.sh (container limits)<br>`test_s02_limits::test_full_volume` |
| 18 | 2 | Start to first healthy response: 60 s | `test_s02_limits::test_restart_at_full_volume`<br>`test_s13_state::test_a_kill_loses_nothing` |
| 19 | 2 | Concurrent requests: up to 50 in flight | `test_s02_limits::test_fifty_in_flight_at_full_volume`<br>`test_s12_retries::test_fifty_copies_at_once` |
| 20 | 2 | Data volume: up to 20 teams, 300 deployments, 100 packages, 3,000 releases, 600 advisories, 30 packages per deployment and 180 days | `test_s02_limits::test_full_volume`<br>`test_s02_limits::test_the_past_at_full_volume`<br>`test_s02_limits::test_plans_at_full_volume`<br>`test_s34_tangled::test_plans_with_many_requirements`<br>`test_s34_tangled::test_every_deployment_runs_its_own_versions`<br>`test_s34_tangled::test_the_slowest_kinds_of_fleet` |
| 21 | 2 | Per-request timeout: 1 s | support.Service.send (every request of every check)<br>`test_s02_limits::test_fifty_in_flight_at_full_volume`<br>`test_s02_limits::test_export_and_import_at_full_volume`<br>`test_s34_tangled::test_every_deployment_runs_its_own_versions`<br>`test_s34_tangled::test_the_slowest_kinds_of_fleet` |
| 22 | 2 | 10 s for `POST /_test/reset` and `POST /_test/import` | support.Service.send<br>`test_s02_limits::test_export_and_import_at_full_volume` |
| 23 | 2 | Disk: kept across a restart of the container | `test_s13_state::test_a_kill_loses_nothing` |
| 24 | 2 | State survives a restart of the container, including one that gives the process no chance to shut down | `test_s13_state::test_a_kill_loses_nothing`<br>`test_s13_state::test_a_reset_and_an_import_survive_a_kill`<br>`test_s02_limits::test_restart_at_full_volume` |
| 25 | 2 | every response the service has sent stays true after it | `test_s13_state::test_every_answered_write_survives_a_kill` |
| 26 | 3 | Every request that changes state carries `day`, an integer 0 or more. | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_large_days_are_exact`<br>`test_s06_bodies::test_days_past_the_64_bit_range` (D11) |
| 27 | 3 | takes the day from the request and never from its own clock | `test_s06_bodies::test_each_accepted_request_raises_the_day` |
| 28 | 3 | A request whose `day` is lower than the highest `day` the service has accepted is refused with `409 stale_time`, changing nothing. | `test_s06_bodies::test_days_never_go_back`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 29 | 3 | The highest accepted `day` rises only with a `200` or `201` response. | `test_s06_bodies::test_each_accepted_request_raises_the_day`<br>`test_s06_bodies::test_already_released`<br>`test_s06_bodies::test_unknown_release`<br>`test_s06_bodies::test_bad_fields` |
| 30 | 3 | A day `d` is in a deployment's windows when `d mod 7` is one of its `windows`. | `test_s10_plans::test_windows` |
| 31 | 3 | three non-negative integers of at most 9 digits each, separated by dots | `test_s06_bodies::test_versions_and_names_at_the_limits`<br>`test_s06_bodies::test_bad_fields` |
| 32 | 3 | with no leading zero (`0` itself is allowed) and nothing else | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_versions_and_names_at_the_limits` |
| 33 | 3 | Versions compare component by component, as numbers: `1.10.0` is newer than `1.9.0`. | `test_s09_exposures::test_ranges`<br>`test_s10_plans::test_an_upgrade_that_closes_the_exposure` |
| 34 | 3 | Any other text where a version is expected is `422 validation_failed`. | `test_s06_bodies::test_bad_fields` |
| 35 | 3 | A version `v` is inside it when `introduced` is null or `v` is at least `introduced`, and `fixed` is null or `v` is older than `fixed`. | `test_s09_exposures::test_ranges` |
| 36 | 3 | When both are versions, `introduced` is older than `fixed`. | `test_s06_bodies::test_bad_fields` |
| 37 | 3 | A package name matches `^[a-z0-9][a-z0-9-]{0,63}$`. | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_versions_and_names_at_the_limits` |
| 38 | 3 | Ids (`team_id`, `deployment_id`, `advisory_id`) match `^[A-Za-z0-9_.:-]{1,64}$`. | `test_s04_contract::test_a_bad_reset_changes_nothing`<br>`test_s04_contract::test_reset_accepts_the_limits`<br>`test_s06_bodies::test_bad_fields`<br>`test_s05_tokens::test_bad_token_bodies` |
| 39 | 3 | Wherever names or ids give an order, they compare as strings, character by character. | `test_s09_exposures::test_ids_sort_as_strings`<br>`test_s06_bodies::test_scan_replaces_the_list` |
| 40 | 4 | `GET /health` returns `200` once the service is ready. | `test_s04_contract::test_health_needs_no_token`<br>`test_s02_limits::test_restart_at_full_volume` |
| 41 | 4 | Errors are `{"error": {"code": "<code>", "message": "<text>"}}` with the status given in this document. | support.Service.send (every refusal of every check) |
| 42 | 4 | A malformed body, a missing field, a wrong type or a value out of range is `422 validation_failed`. | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_bodies_that_are_not_the_named_object` |
| 43 | 4 | A request body, or an object inside it, with a field that is not named for it is `422 validation_failed`. | `test_s06_bodies::test_bodies_that_are_not_the_named_object`<br>`test_s06_bodies::test_bad_fields`<br>`test_s04_contract::test_a_bad_reset_changes_nothing` |
| 44 | 4 | An unknown id in a path is `404 not_found`. | `test_s04_contract::test_unknown_ids_in_a_path`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 45 | 4 | A request is checked in this order, and the first failure is the response: the token, what the caller may do, the ids in the path, the body, a repeated key (§12), `stale_time` (§3), then the state the request needs. | test_s04_contract::test_first_failure_is_the_response (every pair of faults on every keyed POST) |
| 46 | 4 | `POST /_test/reset` replaces all state with the body below and returns `204`. | `test_s04_contract::test_reset_answers_204_and_replaces_everything` |
| 47 | 4 | An invalid body is `422 validation_failed` and changes nothing. | `test_s04_contract::test_a_bad_reset_changes_nothing`<br>`test_s04_contract::test_a_reset_that_is_not_json` |
| 48 | 4 | Ids and tokens are unique non-empty strings. | `test_s04_contract::test_a_bad_reset_changes_nothing` |
| 49 | 4 | `criticality` is an integer from 1 to 5. | `test_s04_contract::test_a_bad_reset_changes_nothing`<br>`test_s04_contract::test_reset_accepts_the_limits` |
| 50 | 4 | `windows` is a non-empty list of distinct integers from 0 to 6. | `test_s04_contract::test_a_bad_reset_changes_nothing`<br>`test_s04_contract::test_reset_accepts_the_limits` |
| 51 | 4 | Every deployment's `team_id` is a listed team. | `test_s04_contract::test_a_bad_reset_changes_nothing` |
| 52 | 4 | After a reset the highest accepted `day` is 0 and there are no releases, advisories, scans or plans. | `test_s04_contract::test_reset_answers_204_and_replaces_everything` |
| 53 | 5 | Every endpoint except `/health` and the `/_test/` endpoints requires `Authorization: Bearer <token>`. | `test_s04_contract::test_reads_by_caller`<br>`test_s04_contract::test_writes_by_caller`<br>`test_s13_state::test_import_restores_everything` |
| 54 | 5 | A missing or unknown token is `401 unauthenticated`. | `test_s04_contract::test_reads_by_caller`<br>`test_s04_contract::test_writes_by_caller`<br>`test_s04_contract::test_authorization_that_is_not_a_bearer_token` |
| 55 | 5 | A token that is known but not allowed to make the call is `403 forbidden`. | `test_s04_contract::test_reads_by_caller`<br>`test_s04_contract::test_writes_by_caller` |
| 56 | 5 | feed: publish releases and advisories; flag an advisory exploited | `test_s04_contract::test_writes_by_caller` |
| 57 | 5 | scanner: report scans | `test_s04_contract::test_writes_by_caller` |
| 58 | 5 | team: read its own deployments and their exposures | `test_s04_contract::test_reads_by_caller`<br>`test_s09_exposures::test_ids_sort_as_strings` |
| 59 | 5 | ops: ask for plans; change deployments; give new tokens; read every deployment, exposure and advisory, and the summary | `test_s04_contract::test_reads_by_caller`<br>`test_s04_contract::test_writes_by_caller` |
| 60 | 5 | Another team's deployment is `404 not_found` to a team, not `403`. | `test_s04_contract::test_reads_by_caller`<br>`test_s09_exposures::test_one_deployments_exposures` |
| 61 | 5 | POST /tokens → 200 {"token": {"team_id": "t1", "day": 12}} | `test_s05_tokens::test_new_token_for_a_team`<br>`test_s05_tokens::test_new_token_for_each_role` |
| 62 | 5 | The body names exactly one of `role`, `feed` or `scanner`, and `team_id`; anything else is `422 validation_failed`. | `test_s05_tokens::test_bad_token_bodies` |
| 63 | 5 | An unknown team is `404 not_found`. | `test_s05_tokens::test_unknown_team`<br>`test_s04_contract::test_unknown_team_comes_before_a_taken_token` |
| 64 | 5 | A token that any caller holds or has held is `409 token_taken`. | `test_s05_tokens::test_a_token_held_or_once_held_is_taken` |
| 65 | 5 | From then on the caller's old token is unknown and the new one acts as that caller. | `test_s05_tokens::test_new_token_for_each_role`<br>`test_s05_tokens::test_new_token_for_a_team` |
| 66 | 5 | The answer does not repeat the token. | `test_s05_tokens::test_new_token_for_each_role`<br>`test_s05_tokens::test_new_token_for_a_team` |
| 67 | 6 | POST /releases → 201 {"release": {...}} | `test_s06_bodies::test_versions_and_names_at_the_limits` |
| 68 | 6 | A package exists once it has a release. | `test_s06_bodies::test_unknown_release` |
| 69 | 6 | Releasing a package and version that are already released is `409 already_released`. | `test_s06_bodies::test_already_released`<br>`test_s12_retries::test_fifty_rivals_one_wins` |
| 70 | 7 | `ranges` holds 1 to 10 ranges. | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_advisory_round_trip` |
| 71 | 7 | `severity` is an integer from 0 to 100 | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_advisory_round_trip` |
| 72 | 7 | `likelihood` an integer from 0 to 1,000 (per mille) | `test_s06_bodies::test_bad_fields`<br>`test_s06_bodies::test_advisory_round_trip` |
| 73 | 7 | The package need not have a release yet. | `test_s06_bodies::test_advisory_round_trip` |
| 74 | 7 | A known `advisory_id` is `409 already_exists`. | `test_s06_bodies::test_advisory_conflicts` |
| 75 | 7 | Accepted: `201` with {"advisory": {..., "published_day": 3, "exploited_day": null}} | `test_s06_bodies::test_advisory_round_trip` |
| 76 | 7 | POST /advisories/{advisory_id}/exploited → 200 {"advisory": {..., "exploited_day": 9}} | `test_s06_bodies::test_advisory_round_trip` |
| 77 | 7 | An advisory already flagged is `409 already_exploited`. | `test_s06_bodies::test_advisory_conflicts` |
| 78 | 7 | `GET /advisories/{advisory_id}` (ops) returns `{"advisory": {...}}`. | `test_s06_bodies::test_advisory_round_trip` |
| 79 | 8 | The list replaces everything the deployment runs; an empty list means it runs nothing. | `test_s06_bodies::test_scan_replaces_the_list` |
| 80 | 8 | A package listed twice is `422 validation_failed`. | `test_s06_bodies::test_bad_fields` |
| 81 | 8 | A package and version that have not been released is `409 unknown_release`. | `test_s06_bodies::test_unknown_release` |
| 82 | 8 | GET /deployments/{deployment_id}: the record's fields | `test_s06_bodies::test_scan_replaces_the_list`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 83 | 8 | `packages` is in package order. | `test_s06_bodies::test_scan_replaces_the_list` |
| 84 | 8 | `last_scan_day` is `null` before the first scan. | `test_s06_bodies::test_scan_replaces_the_list`<br>`test_s06_bodies::test_changes` |
| 85 | 8 | A change carries `day` and at least one of `criticality` and `windows`, each as in §4. | `test_s06_bodies::test_a_change_needs_something_to_change`<br>`test_s06_bodies::test_changes`<br>`test_s06_bodies::test_bad_fields` |
| 86 | 8 | From the change's `day` on, the deployment has the new values: its record, its weights (§11) and the plans asked for after the change (§10) use them. | `test_s06_bodies::test_changes`<br>`test_s09_exposures::test_a_change_moves_the_weight_not_the_fix_by`<br>`test_s10_plans::test_a_plan_follows_the_latest_scan_change_and_release` |
| 87 | 8 | A change does not move the fix-by day of an exposure already open. | `test_s09_exposures::test_a_change_moves_the_weight_not_the_fix_by` |
| 88 | 9 | It opens on the day rule 2 starts to hold, through a scan or through the advisory's publication | `test_s09_exposures::test_fix_by_and_overdue`<br>`test_s09_exposures::test_opened_by_publication` |
| 89 | 9 | closes on the day it stops holding | `test_s09_exposures::test_an_exposure_that_comes_back_is_new` |
| 90 | 9 | An exposure that closes and later holds again is a new exposure. | `test_s09_exposures::test_an_exposure_that_comes_back_is_new` |
| 91 | 9 | `version` is the version the deployment runs. | `test_s09_exposures::test_a_change_of_version_keeps_the_exposure` |
| 92 | 9 | `fix_by = opened_day + 7` for `severity` 90 or more, `+ 30` for 70 to 89, `+ 90` for 40 to 69 and `+ 180` below 40. | `test_s09_exposures::test_fix_by_and_overdue` |
| 93 | 9 | `exploited` is true once the advisory has an `exploited_day`. | `test_s09_exposures::test_exploited` |
| 94 | 9 | `overdue` is true when the highest accepted `day` is greater than `fix_by`. | `test_s09_exposures::test_fix_by_and_overdue` |
| 95 | 9 | the open exposures in `deployment_id` order, then `advisory_id` | `test_s09_exposures::test_ids_sort_as_strings` |
| 96 | 9 | A team sees only its own deployments' exposures; ops sees all. | `test_s09_exposures::test_ids_sort_as_strings` |
| 97 | 9 | `deployment_id` (only that deployment's) | `test_s09_exposures::test_one_deployments_exposures` |
| 98 | 9 | `limit` (1 to 500, default 100) | `test_s09_exposures::test_default_limit`<br>`test_s09_exposures::test_limit_ends`<br>`test_s09_exposures::test_bad_queries` |
| 99 | 9 | has_more: bool | `test_s09_exposures::test_default_limit`<br>`test_s09_exposures::test_ids_sort_as_strings` |
| 100 | 9 | `after`: the list continues with the exposures that sort after it | `test_s09_exposures::test_after_need_not_name_an_open_exposure` |
| 101 | 9 | A `deployment_id` that is unknown, or is another team's to a team, is `404 not_found`. | `test_s09_exposures::test_one_deployments_exposures` |
| 102 | 9 | A `limit` outside its range or an `after` that is not two ids joined by `/` is `422 validation_failed`. | `test_s09_exposures::test_bad_queries` |
| 103 | 10 | POST /plans → 201 {"plan": {"day", "slots", "upgrades": [...]}} | `test_s10_plans::test_an_upgrade_that_closes_the_exposure` |
| 104 | 10 | `slots` is an integer from 0 to 1,000. | `test_s06_bodies::test_bad_fields`<br>`test_s10_plans::test_slots` |
| 105 | 10 | There is one plan per day: asking for a plan for a day that already has one is `409 already_planned`. | `test_s10_plans::test_one_plan_per_day`<br>`test_s12_retries::test_fifty_rivals_one_wins` |
| 106 | 10 | An upgrade closes an exposure when the advisory's ranges do not contain the upgrade's version. | `test_s10_plans::test_an_upgrade_that_closes_the_exposure` |
| 107 | 10 | A plan changes nothing a deployment runs (§1, rule 1). | `test_s10_plans::test_a_plan_changes_nothing_but_the_day` |
| 108 | 11 | weight = criticality × severity × (10 if the advisory's exploited_day ≤ d else 1) × (5 if d > fix_by else 1) | `test_s09_exposures::test_exploited`<br>`test_s09_exposures::test_fix_by_and_overdue`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 109 | 11 | with the criticality the deployment has on day `d` (§8) | `test_s09_exposures::test_a_change_moves_the_weight_not_the_fix_by` |
| 110 | 11 | `GET /summary` (ops) returns the fleet as of the highest accepted `day` | `test_s10_plans::test_random_fleets_match_the_model`<br>`test_s09_exposures::test_summary_of_an_empty_fleet` |
| 111 | 11 | `exploited_open` counts open exposures whose `exploited` is true. | `test_s09_exposures::test_exploited` |
| 112 | 11 | `risk` is the sum of the weights of the open exposures on that day. | `test_s10_plans::test_random_fleets_match_the_model`<br>`test_s09_exposures::test_a_change_moves_the_weight_not_the_fix_by` |
| 113 | 11 | A quarter's **loss** is the sum, over its days, of the weights of the exposures that hold once that day's plan has been carried out. | `test_quarters::test_default_quarter`<br>`test_quarters::test_largest_quarter` (the simulator adds it up; the service never reports it) |
| 114 | 12 | require an `Idempotency-Key` header of 1 to 200 characters; a missing or invalid one is `422 validation_failed` | `test_s12_retries::test_key_lengths`<br>`test_s12_retries::test_key_of_one_character` |
| 115 | 12 | Keys are scoped to the caller, not to its token: a caller keeps its keys when it gets a new token. | `test_s12_retries::test_keys_belong_to_the_caller`<br>`test_s12_retries::test_keys_survive_a_new_token` |
| 116 | 12 | Repeating a request with the same key and the same body returns the first response again, status and body | `test_s12_retries::test_a_repeat_returns_the_first_response`<br>`test_s12_retries::test_a_repeated_flag_and_advisory_show_the_first_answer` |
| 117 | 12 | and changes nothing: no second release, advisory, scan, change or plan | `test_s12_retries::test_a_repeat_returns_the_first_response`<br>`test_s12_retries::test_a_repeated_scan_does_not_undo_a_later_one`<br>`test_s12_retries::test_fifty_copies_at_once` |
| 118 | 12 | That includes a first response that was a refusal. | `test_s12_retries::test_refusals_are_repeated_after_the_cause_is_gone`<br>`test_s13_state::test_a_kill_loses_nothing` and `test_import_restores_everything` (after a kill and an import, cause gone) |
| 119 | 12 | The same key with a different body or on a different path is `409 idempotency_key_reuse`. | `test_s12_retries::test_reuse_of_a_key` |
| 120 | 12 | A repeat is recognised before the `stale_time` check, so a retry of an earlier request still returns its response. | `test_s12_retries::test_a_repeat_returns_the_first_response`<br>`test_s12_retries::test_reuse_of_a_key` |
| 121 | 12 | A repeat is recognised after a restart of the container (§2). | `test_s13_state::test_a_kill_loses_nothing`<br>`test_s13_state::test_every_answered_write_survives_a_kill` |
| 122 | 13 | `GET /_test/export` returns a JSON document from which `POST /_test/import` restores the service | `test_s13_state::test_import_restores_everything`<br>`test_s13_state::test_an_export_of_a_fresh_service` |
| 123 | 13 | the teams, deployments and tokens of the reset, every release, advisory, scan, change, new token, exposure and plan, the highest accepted `day`, and the completed responses of §12 | `test_s13_state::test_import_restores_everything` |
| 124 | 13 | A successful import returns `204`. | `test_s13_state::test_import_restores_everything` |
| 125 | 13 | After an import, the service behaves as the exporting one would have. | `test_s13_state::test_an_imported_service_plans_as_the_exporter_would`<br>`test_s13_state::test_a_reset_and_an_import_survive_a_kill`<br>`test_s13_state::test_import_restores_everything` |
| 126 | 13 | An import of a document the service did not produce is `422 validation_failed` and changes nothing. | `test_s27_altered::test_every_edit_is_refused`<br>`test_s27_altered::test_parts_of_two_documents`<br>`test_s27_altered::test_text_around_a_document`<br>`test_s27_altered::test_a_refused_document_leaves_nothing_for_a_restart`<br>`test_s13_state::test_a_document_the_service_did_not_produce` |
| 127 | 14 | The following policy satisfies this document. | `test_quarters::test_default_quarter` (played with the starting policy, every rule checked) |
| 128 | 14 | list each open exposure on a deployment whose windows include the plan's day and which some released version newer than the one the deployment runs would close | `test_s14_starting_policy::test_random_fleets`<br>`test_s14_starting_policy::test_an_exposure_nothing_closes_takes_no_slot` |
| 129 | 14 | Rank them by weight on that day, highest first | `test_s14_starting_policy::test_weights_are_those_of_the_plans_day`<br>`test_s14_starting_policy::test_random_fleets` |
| 130 | 14 | on a tie, the lower `deployment_id`, then the lower `advisory_id` | `test_s14_starting_policy::test_ties_go_to_the_lower_deployment_then_the_lower_advisory`<br>`test_s14_starting_policy::test_random_fleets` |
| 131 | 14 | if the plan has no upgrade yet for that deployment and package, add one to the oldest released version newer than the one the deployment runs that lies outside every range of that advisory | `test_s14_starting_policy::test_the_heaviest_exposure_chooses_the_version`<br>`test_s14_starting_policy::test_random_fleets` |
| 132 | 14 | Stop when the plan has `slots` upgrades or the list ends. | `test_s14_starting_policy::test_random_fleets` |
| 133 | 14 | A service that plans better than this policy ends the same quarter with a lower one. | `test_quarters::test_default_quarter`<br>`test_quarters::test_largest_quarter` |

## Stage 2

| # | Section | Requirement | Covered by |
|---|---|---|---|
| 134 | Intro | The stage-1 requirements continue to apply, with the changes below. | rows 1 to 133 above, run against this service |
| 135 | Ecosystems | Every package belongs to an **ecosystem**: `plain`, `wren`, `heron` or `crane`. | `test_s21_ecosystems::test_one_name_in_four_ecosystems`<br>`test_s06_bodies::test_bad_fields` |
| 136 | Ecosystems | `libz` in `wren` and `libz` in `crane` are two packages, each with its own releases and advisories. | `test_s21_ecosystems::test_one_name_in_four_ecosystems`<br>`test_s21_ecosystems::test_the_same_text_is_a_release_of_one_ecosystem_only` |
| 137 | Ecosystems | A deployment may run both. | `test_s21_ecosystems::test_one_name_in_four_ecosystems` |
| 138 | Ecosystems | Without it, the package is in `plain`. | `test_s21_ecosystems::test_without_an_ecosystem_it_is_plain` |
| 139 | Ecosystems | Any other value is `422 validation_failed`. (bodies) | `test_s06_bodies::test_bad_fields` |
| 140 | Ecosystems | Wherever §1-§14 speak of a package, they mean a package in its ecosystem. | `test_s10_plans::test_random_fleets_match_the_model`<br>`test_s21_ecosystems::test_one_name_in_four_ecosystems` |
| 141 | Ecosystems | Every record that names a package carries its ecosystem beside it (release, advisory, deployment, exposure, upgrade) | `test_s21_ecosystems::test_one_name_in_four_ecosystems`<br>`test_s10_plans::test_random_fleets_match_the_model`<br>`test_s06_bodies::test_advisory_round_trip` |
| 142 | Ecosystems | A deployment's `packages` are in order of ecosystem name, then package name, each compared as a string (§3). | `test_s21_ecosystems::test_packages_are_in_order_of_ecosystem_then_name` |
| 143 | Ecosystems | `GET /exposures` takes one more optional query parameter, `ecosystem`: only the exposures of packages in that ecosystem. | `test_s21_ecosystems::test_the_ecosystem_filter`<br>`test_s02_limits::test_full_volume` |
| 144 | Ecosystems | Any other value is `422 validation_failed`. (query) | `test_s21_ecosystems::test_bad_ecosystem_filters` |
| 145 | Versions | Each ecosystem has its own version text and its own order | `test_s21_ecosystems::test_a_version_is_read_in_its_ecosystem`<br>`test_s20_versions::test_the_grammar` |
| 146 | Versions | text that is not a version of the package's ecosystem, or is longer than 64 characters, is `422 validation_failed` | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 147 | Versions | A range's bounds are in its advisory's ecosystem. | `test_s21_ecosystems::test_a_version_is_read_in_its_ecosystem`<br>`test_s20_versions::test_a_range_must_begin_before_it_ends` |
| 148 | Versions | Two versions are **the same version** when neither is older than the other, even when they are written differently. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s21_ecosystems::test_each_record_keeps_its_own_text` |
| 149 | Versions | Every rule that compares versions uses this order | `test_s20_versions::test_the_order_of_random_versions`<br>`test_s21_ecosystems::test_the_same_version_is_no_upgrade` |
| 150 | Versions | every rule about a released version means the same version, not the same text | `test_s21_ecosystems::test_each_record_keeps_its_own_text`<br>`test_s22_yanks::test_a_yank_names_the_release_as_released` |
| 151 | Versions | Records keep a version as the request that gave it wrote it: a release as released, ranges as published, a deployment's `packages` and an exposure's `version` as the latest scan wrote them | `test_s21_ecosystems::test_each_record_keeps_its_own_text`<br>`test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 152 | Versions | and an upgrade as the plan wrote it | `test_s24_slots::test_the_upgrade_names_the_release_as_released` |
| 153 | Versions | a **number** is a non-negative integer written in decimal with at most 9 digits and no leading zero (`0` itself is allowed) | `test_s20_versions::test_the_grammar` |
| 154 | Versions, plain | three numbers separated by dots, compared component by component | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_grammar` |
| 155 | Versions, wren | `MAJOR.MINOR.PATCH`, optionally followed by `-` and a pre-release, optionally followed by `+` and build metadata | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 156 | Versions, wren | one or more identifiers separated by dots. An identifier is one or more of the characters `0-9`, `A-Z`, `a-z` and `-`. | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 157 | Versions, wren | A pre-release identifier made only of digits is numeric and must be a number. Any other identifier is alphanumeric. | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_the_order_of_chosen_versions` |
| 158 | Versions, wren | 1. `MAJOR.MINOR.PATCH`, as in `plain`. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 159 | Versions, wren | 2. A version without a pre-release is newer than one with a pre-release. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 160 | Versions, wren | 3. Two pre-releases compare identifier by identifier from the left: two numeric identifiers as numbers, two alphanumeric identifiers as strings | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 161 | Versions, wren | 3. and a numeric identifier is newer than an alphanumeric one | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 162 | Versions, wren | 3. A pre-release whose identifiers are all equal to the first identifiers of a longer one is older than it. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 163 | Versions, wren | 4. Build metadata is ignored. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 164 | Versions, heron | An optional epoch and `!`, then a release, then at most one suffix | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 165 | Versions, heron | The release is one to five numbers separated by dots. | `test_s20_versions::test_the_grammar` |
| 166 | Versions, heron | The suffix is one of `a`, `b` or `rc` followed by a number, or `.post` or `.dev` followed by a number. Nothing else may follow the release. | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 167 | Versions, heron | A version without one has epoch 0. 1. The epoch, as a number. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 168 | Versions, heron | 2. The release, component by component as numbers, the shorter one taken as followed by zeros. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 169 | Versions, heron | 3. `.dev` is older than `a`, which is older than `b`, then `rc`, then no suffix, then `.post`. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 170 | Versions, heron | 4. Two suffixes of the same kind, by their number. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 171 | Versions, crane | An optional epoch and `:`, then an upstream part, then optionally `-` and a revision. The upstream part starts with a digit. | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 172 | Versions, crane | A run of digits in either is at most 9 digits long and may have leading zeros. | `test_s20_versions::test_the_grammar`<br>`test_s20_versions::test_random_texts` |
| 173 | Versions, crane | A version without one has epoch 0. A version without a revision has revision `0`. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 174 | Versions, crane | compare by the epoch, as a number, then the upstream parts, then the revisions | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 175 | Versions, crane | splitting each, from the left, into alternating runs ... Runs compare in turn, at the first pair that differs | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 176 | Versions, crane | Two digit runs compare as numbers; an empty run is 0. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 177 | Versions, crane | `~` is older than the end of a run, which is older than any letter; letters are older than `.`, which is older than `+`. Letters compare as strings. | `test_s20_versions::test_the_order_of_chosen_versions`<br>`test_s20_versions::test_the_order_of_random_versions` |
| 178 | Plans | the upgrades of one `wren`, `heron` or `crane` package to the same version take one slot together, on however many deployments | `test_s24_slots::test_a_slot_is_shared_except_in_plain`<br>`test_s24_slots::test_two_versions_of_a_package_take_two_slots` |
| 179 | Plans | Each upgrade of a `plain` package takes a slot of its own. | `test_s24_slots::test_a_slot_is_shared_except_in_plain`<br>`test_s10_plans::test_a_fleet_of_plain_packages_matches_the_model` |
| 180 | Plans | 3. A plan's upgrades take at most `slots` slots, with at most one upgrade per deployment and package. | `test_s10_plans::test_random_fleets_match_the_model`<br>`test_s24_slots::test_a_slot_is_shared_except_in_plain` |
| 181 | Plans | 4. A plan's upgrades take fewer than `slots` slots only when no further upgrade allowed by 3 would close an open exposure. | `test_s10_plans::test_random_fleets_match_the_model`<br>`test_s24_slots::test_a_slot_is_shared_except_in_plain` |
| 182 | Plans | an upgrade of `heron libz` to `2.1` on `d4` takes a second, and one of `crane libz` to `2.0` a third | `test_s24_slots::test_the_same_name_in_two_ecosystems_takes_two_slots`<br>`test_s24_slots::test_two_versions_of_a_package_take_two_slots` |
| 183 | Yanked releases | POST /yanks (feed) → 200 {"yank": {...}} | `test_s22_yanks::test_a_yank_names_the_release_as_released`<br>`test_s04_contract::test_writes_by_caller` |
| 184 | Yanked releases | `ecosystem` is optional, as for a release | `test_s21_ecosystems::test_without_an_ecosystem_it_is_plain`<br>`test_s22_yanks::test_a_yank_names_the_release_as_released` |
| 185 | Yanked releases | `version` names a released version, and the answer names that release as it was released | `test_s22_yanks::test_a_yank_names_the_release_as_released` |
| 186 | Yanked releases | A version that has not been released is `409 unknown_release` | `test_s22_yanks::test_only_released_versions_can_be_yanked` |
| 187 | Yanked releases | a release already yanked is `409 already_yanked` | `test_s22_yanks::test_a_yank_names_the_release_as_released`<br>`test_s12_retries::test_fifty_rivals_one_wins` |
| 188 | Yanked releases | A yank takes an `Idempotency-Key` as in §12. | `test_s22_yanks::test_a_repeated_yank`<br>`test_s12_retries::test_key_lengths`<br>`test_s12_retries::test_fifty_copies_at_once`<br>`test_s13_state::test_a_kill_loses_nothing` |
| 189 | Yanked releases | From the yank on, no plan upgrades to the yanked release | `test_s22_yanks::test_no_plan_upgrades_to_a_yanked_release`<br>`test_s10_plans::test_random_fleets_match_the_model`<br>`test_s13_state::test_yanks_and_freezes_still_hold` |
| 190 | Yanked releases | A scan may still report a yanked release. | `test_s22_yanks::test_a_yank_leaves_the_rest_alone` |
| 191 | Freezes | POST /freezes (team (own deployments), ops) → 201 {"freeze": {...}} | `test_s23_freezes::test_a_freeze_from_its_first_day_to_its_last`<br>`test_s23_freezes::test_who_may_freeze` |
| 192 | Freezes | `from` is a day, at least `day`; `until` is a day, at least `from`. | `test_s23_freezes::test_bounds`<br>`test_s23_freezes::test_a_freeze_of_one_day_that_starts_today`<br>`test_s06_bodies::test_bad_fields` |
| 193 | Freezes | An unknown deployment, or another team's to a team, is `404 not_found`. | `test_s23_freezes::test_who_may_freeze`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 194 | Freezes | A freeze takes an `Idempotency-Key` as in §12. | `test_s23_freezes::test_a_repeated_freeze`<br>`test_s12_retries::test_key_lengths`<br>`test_s13_state::test_a_kill_loses_nothing` |
| 195 | Freezes | A deployment is frozen on every day from `from` to `until` of each of its freezes. | `test_s23_freezes::test_a_freeze_from_its_first_day_to_its_last`<br>`test_s23_freezes::test_freezes_add_up`<br>`test_s13_state::test_yanks_and_freezes_still_hold` |
| 196 | Freezes | On a day it is frozen, a plan has no upgrade of it, whatever its windows | `test_s23_freezes::test_a_frozen_deployment_is_left_out_whatever_its_windows`<br>`test_s10_plans::test_random_fleets_match_the_model` |
| 197 | Upgrades | `POST /_test/import` also accepts a document exported by the stage-1 service. | `test_s25_upgrade::test_everything_is_there`<br>`test_s25_upgrade::test_a_fresh_service`<br>`test_s27_altered::test_the_same_document_written_anew`<br>`test_s27_altered::test_every_edit_is_refused`<br>`test_s25_upgrade::test_an_altered_document` |
| 198 | Upgrades | Every package in it is in `plain` | `test_s25_upgrade::test_everything_is_there` |
| 199 | Upgrades | and the quarter continues from where the export left it | `test_s25_upgrade::test_the_quarter_goes_on`<br>`test_s25_upgrade::test_the_rules_go_on_from_before`<br>`test_s25_upgrade::test_an_earlier_quarter_ends_here` |
| 200 | Upgrades | A response completed before the export is repeated exactly as it was. | `test_s25_upgrade::test_answers_from_before_are_repeated_byte_for_byte` |
| 201 | Dashboard | `GET /dashboard` serves a page for the operations team and needs no token. | `test_s26_dashboard::test_the_page_needs_no_token` |
| 202 | Dashboard | It is served by the service itself and loads nothing from any other host. | `test_s26_dashboard::test_the_page_source_names_no_other_host`<br>the `page` fixture: every request of every browser check |
| 203 | Dashboard | `dashboard-token`: Text input for the ops token | `test_s26_dashboard::test_before_open` |
| 204 | Dashboard | `dashboard-open`: Button. Reads the fleet with the token in `dashboard-token` and shows it | `test_s26_dashboard::test_the_whole_fleet`<br>`test_s26_dashboard::test_opening_again_keeps_nothing_stale`<br>`test_s26_dashboard::test_before_open` |
| 205 | Dashboard | `dashboard-refresh`: Button. Reads the fleet again, keeping the token and the ecosystem filter | `test_s26_dashboard::test_refresh_reads_again_and_keeps_the_filter`<br>`test_s26_dashboard::test_refresh_keeps_the_token_that_was_opened` |
| 206 | Dashboard | `dashboard-error`: Visible, with a message, when the token is not the ops token. | `test_s26_dashboard::test_a_token_that_is_not_the_ops_token`<br>`test_s26_dashboard::test_a_token_replaced_before_a_refresh`<br>`test_s26_dashboard::test_a_token_replaced_before_the_filter_changes` |
| 207 | Dashboard | No part of the fleet is shown with it. | `test_s26_dashboard::test_a_token_that_is_not_the_ops_token`<br>`test_s26_dashboard::test_a_late_fleet_does_not_show_under_an_error` |
| 208 | Dashboard | Absent or hidden otherwise | `test_s26_dashboard::test_before_open`<br>`test_s26_dashboard::test_a_late_refusal_does_not_hide_the_fleet`<br>`test_s26_dashboard::test_a_lost_connection_is_not_a_wrong_token` |
| 209 | Dashboard | The five fields of `GET /summary`, each as a plain decimal integer | `test_s26_dashboard::test_the_whole_fleet`<br>`test_s26_dashboard::test_an_empty_fleet` |
| 210 | Dashboard | `exposures-ecosystem`: `select` with five options, whose values are the empty string (every ecosystem) and the four ecosystems. | `test_s26_dashboard::test_the_ecosystem_select` |
| 211 | Dashboard | Choosing one shows the matching exposures | `test_s26_dashboard::test_the_ecosystem_select`<br>`test_s26_dashboard::test_no_match`<br>`test_s26_dashboard::test_the_last_filter_wins` |
| 212 | Dashboard | `exposures`: Container. Its children are the exposure rows: the first 50 exposures of `GET /exposures` in the chosen ecosystem, in that order | `test_s26_dashboard::test_the_first_fifty`<br>`test_s26_dashboard::test_awkward_ids_in_order` |
| 213 | Dashboard | `exposure-{deployment_id}/{advisory_id}`: One exposure's row | `test_s26_dashboard::test_awkward_ids_in_order`<br>`test_s26_dashboard::test_the_whole_fleet` |
| 214 | Dashboard | `-package`: The ecosystem and the package, as `heron libz` | `test_s26_dashboard::test_the_whole_fleet` |
| 215 | Dashboard | `-version`: The exposure's `version` | `test_s26_dashboard::test_the_whole_fleet` |
| 216 | Dashboard | `-due`: The exposure's `fix_by`, as a plain decimal integer | `test_s26_dashboard::test_the_whole_fleet` |
| 217 | Dashboard | `-state`: `exploited` when the exposure is exploited, else `overdue` when it is overdue, else `open` | `test_s26_dashboard::test_the_whole_fleet` |
| 218 | Dashboard | Before `dashboard-open` succeeds, no `summary-*` or `exposure-*` element is visible. | `test_s26_dashboard::test_before_open`<br>`test_s26_dashboard::test_a_token_that_is_not_the_ops_token` |
| 219 | Starting policy | every package in its ecosystem, every version compared in that ecosystem's order, slots counted as in "Plans" | `test_s14_starting_policy::test_random_fleets`<br>`test_s14_starting_policy::test_the_oldest_in_the_ecosystems_order`<br>`test_quarters::test_default_quarter` |
| 220 | Starting policy | no deployment frozen on the plan's day and no yanked release | `test_s14_starting_policy::test_yanked_and_frozen_in_the_policy`<br>`test_s14_starting_policy::test_random_fleets` |
| 221 | Starting policy | the oldest that closes the exposure and leaves the plan's upgrades taking at most `slots` slots | `test_s14_starting_policy::test_a_newer_version_that_shares_a_slot`<br>`test_s14_starting_policy::test_random_fleets` |
| 222 | Starting policy | an exposure that no such version closes is passed over, and the walk goes on to the end of the list | `test_s14_starting_policy::test_passed_over_when_no_version_fits`<br>`test_s14_starting_policy::test_free_riders_after_the_slots_are_full` |
| 223 | Starting policy | The upgrade it adds names the release as it was released. | `test_s14_starting_policy::test_yanked_and_frozen_in_the_policy`<br>`test_s14_starting_policy::test_random_fleets` |
| 224 | Requirements | A release may carry `"requires"`: a list of up to 10 requirements | `test_s30_requires::test_up_to_ten`<br>`test_s06_bodies::test_bad_fields` |
| 225 | Requirements | each naming another package of the same ecosystem and a range of its versions | `test_s30_requires::test_the_record_shows_what_was_sent`<br>`test_s30_requires::test_a_version_of_another_ecosystem`<br>`test_s31_via::test_one_name_in_two_ecosystems` |
| 226 | Requirements | A release without `requires` requires nothing. | `test_s30_requires::test_a_release_without_requires_shows_an_empty_list`<br>`test_s31_via::test_shapes` |
| 227 | Requirements | Ranges are as in §3 | `test_s06_bodies::test_bad_fields`<br>`test_s30_requires::test_the_record_shows_what_was_sent` |
| 228 | Requirements | in the ecosystem's order ("Versions") | `test_s30_requires::test_ranges_are_read_in_the_ecosystems_order`<br>`test_s30_requires::test_the_same_version_written_twice_is_an_empty_range`<br>`test_s32_sets::test_random_fleets` |
| 229 | Requirements | A requirement names a package other than the release's own | `test_s30_requires::test_its_own_package_and_a_package_twice`<br>`test_s06_bodies::test_bad_fields` |
| 230 | Requirements | at most once per release | `test_s30_requires::test_its_own_package_and_a_package_twice`<br>`test_s06_bodies::test_bad_fields` |
| 231 | Requirements | The package it names need not have a release yet. | `test_s30_requires::test_the_record_shows_what_was_sent` |
| 232 | Requirements | The release record always shows `requires` | `test_s30_requires::test_the_record_shows_what_was_sent` |
| 233 | Requirements | `[]` when there is none | `test_s30_requires::test_a_release_without_requires_shows_an_empty_list` |
| 234 | Requirements | A package **requires** another on a deployment when the release of the version the deployment runs lists it. | `test_s31_via::test_via_follows_the_versions_that_run`<br>`test_s31_via::test_a_requirement_that_does_not_hold_still_brings_it_in`<br>`test_s31_via::test_a_yanked_release_still_requires` |
| 235 | Requirements | The requirement **holds** when the deployment runs the required package at a version inside the requirement's range. | `test_s32_sets::test_an_upgrade_that_breaks_a_requirement`<br>`test_s32_sets::test_an_upgrade_whose_own_requirement_fails`<br>`test_s32_sets::test_random_fleets` |
| 236 | Top-level | A package a deployment runs is **top-level** when no other package the deployment runs requires it. | `test_s31_via::test_shapes`<br>`test_s31_via::test_random_requirements` |
| 237 | Top-level | Every exposure gains `via`: the top-level packages from which the exposure's package can be reached by following requirements between packages the deployment runs | `test_s31_via::test_shapes`<br>`test_s31_via::test_thirty_packages_in_a_chain`<br>`test_s31_via::test_thirty_packages_every_way`<br>`test_s31_via::test_random_requirements` |
| 238 | Top-level | including the package itself when it is top-level | `test_s31_via::test_shapes`<br>`test_s31_via::test_via_follows_the_versions_that_run` |
| 239 | Top-level | Each is named by its package name | `test_s31_via::test_one_name_in_two_ecosystems` |
| 240 | Top-level | in package order | `test_s31_via::test_shapes` |
| 241 | Top-level | without repeats | `test_s31_via::test_shapes` |
| 242 | Top-level | the list is empty when no top-level package reaches it | `test_s31_via::test_shapes`<br>`test_s31_via::test_random_requirements` |
| 243 | Plans (3) | After a deployment's upgrades in a plan are carried out together, every requirement of an upgraded package holds | `test_s32_sets::test_an_upgrade_whose_own_requirement_fails`<br>`test_s32_sets::test_random_fleets` |
| 244 | Plans (3) | and so does every requirement on an upgraded package | `test_s32_sets::test_an_upgrade_that_breaks_a_requirement`<br>`test_s32_sets::test_requirements_already_broken`<br>`test_s32_sets::test_random_fleets` |
| 245 | Plans (3) | 4. A plan's upgrades take fewer than `slots` slots only when no set of upgrades of one deployment, which rule 3 allows to be added to the plan together, would close an open exposure. | `test_s32_sets::test_random_fleets`<br>`test_s32_sets::test_every_number_of_slots`<br>`test_s32_sets::test_long_chains`<br>`test_s32_sets::test_a_set_around_a_ring`<br>`test_s32_sets::test_a_set_joins_slots_already_in_the_plan`<br>`test_s32_sets::test_the_models_search_finds_the_smallest_sets`<br>`test_s34_tangled::test_dense_requirements`<br>`test_s34_tangled::test_a_planted_set_of_thirty`<br>`test_s34_tangled::test_the_hardest_planted_sets`<br>`test_s34_tangled::test_a_planted_set_for_many_deployments`<br>`test_s34_tangled::test_dense_requirements_on_many_deployments`<br>`test_s34_tangled::test_every_deployment_runs_its_own_versions`<br>`test_s34_tangled::test_a_planted_set_for_deployments_that_run_the_same`<br>`test_s34_tangled::test_the_smallest_sets_are_found_first`<br>`test_s34_tangled::test_the_smallest_sets_among_many_releases`<br>`test_s34_tangled::test_sets_of_five_are_sampled` |
| 246 | Plans (3) | A deployment's upgrades on one day are carried out at the same time. | `test_s32_sets::test_a_set_around_a_ring`<br>`test_s32_sets::test_the_example_of_the_text` |
| 247 | Plans (3) | moving both clients to `2.0.0` and `libz` to `1.1.0` together closes the exposure, so rule 4 requires a plan that takes fewer than three slots to close it | `test_s32_sets::test_the_example_of_the_text` |
| 248 | Plans (3) | Moving to the also released `libz 2.0.0` would break the worker's requirement. | `test_s32_sets::test_the_example_of_the_text` |
| 249 | Plans (3) | With two slots no set fits, and the exposure may stay open. | `test_s32_sets::test_the_example_of_the_text` |
| 250 | The past | `GET /exposures` and `GET /summary` accept an `as_of` query parameter: a day | `test_s33_as_of::test_every_day_is_shown_as_it_was_shown_then`<br>`test_s33_as_of::test_from_0_to_the_highest_accepted_day` |
| 251 | The past | an integer from 0 to the highest accepted `day` | `test_s33_as_of::test_from_0_to_the_highest_accepted_day`<br>`test_s33_as_of::test_refused_and_repeated_requests_leave_the_past_alone`<br>`test_s33_as_of::test_days_far_apart` |
| 252 | The past | Anything else is `422 validation_failed` | `test_s33_as_of::test_from_0_to_the_highest_accepted_day` |
| 253 | The past | checked after `limit` and `after` | `test_s33_as_of::test_the_other_checks_come_first` (the answer is the same 422, so only the order against the other checks shows) |
| 254 | The past | the response shows the fleet as it stood at the end of that day, after every request whose `day` was at most `as_of` | `test_s33_as_of::test_every_day_is_shown_as_it_was_shown_then`<br>`test_s33_as_of::test_days_without_requests`<br>`test_s33_as_of::test_as_of_the_highest_day_is_now`<br>`test_s33_as_of::test_every_export_has_the_whole_past` |
| 255 | The past | and nothing later | `test_s33_as_of::test_what_came_later_does_not_show`<br>`test_s33_as_of::test_pages_of_the_past_stand_still` |
| 256 | The past | The exposures are those open at the end of that day | `test_s33_as_of::test_closed_and_opened_again_on_one_day`<br>`test_s33_as_of::test_days_without_requests` |
| 257 | The past | with the `version` and `via` they had then | `test_s33_as_of::test_the_version_and_via_of_that_day` |
| 258 | The past | `exploited` is whether the advisory's `exploited_day` is at most `as_of` | `test_s33_as_of::test_days_without_requests` |
| 259 | The past | `overdue` whether `as_of` is greater than `fix_by` | `test_s33_as_of::test_days_without_requests` |
| 260 | The past | The summary's `day` is `as_of` | `test_s33_as_of::test_days_without_requests`<br>`test_s33_as_of::test_days_far_apart` |
| 261 | The past | its counts and `risk` are worked out from those exposures with weights on that day (§11) | `test_s33_as_of::test_days_without_requests`<br>`test_s33_as_of::test_changes_show_from_their_day_on` |
| 262 | The past | Every other query parameter of `GET /exposures` applies as without `as_of`. | `test_s33_as_of::test_every_day_is_shown_as_it_was_shown_then`<br>`test_s33_as_of::test_the_other_checks_come_first`<br>`test_s33_as_of::test_pages_of_the_past_stand_still` |
| 263 | The past | `GET /deployments/{deployment_id}` accepts `as_of` too, with the same rule | `test_s33_as_of::test_from_0_to_the_highest_accepted_day`<br>`test_s33_as_of::test_the_other_checks_come_first` |
| 264 | The past | the criticality and windows it had then | `test_s33_as_of::test_changes_show_from_their_day_on` |
| 265 | The past | what its latest scan up to that day reported | `test_s33_as_of::test_days_without_requests`<br>`test_s33_as_of::test_closed_and_opened_again_on_one_day` |
| 266 | The past | that scan's `day` as `last_scan_day` | `test_s33_as_of::test_days_without_requests` |
| 267 | The past | `null` when there was none | `test_s33_as_of::test_days_without_requests` |
| 268 | Upgrades (3) | `POST /_test/import` also accepts a document exported by the stage-2 service. | `test_s25_upgrade::test_everything_is_there`<br>`test_s25_upgrade::test_a_fresh_service`<br>`test_s27_altered::test_the_same_document_written_anew` |
| 269 | Upgrades (3) | Its releases require nothing | `test_s25_upgrade::test_everything_is_there`<br>`test_s25_upgrade::test_the_rules_go_on_from_before` |
| 270 | Upgrades (3) | every package keeps its ecosystem | `test_s25_upgrade::test_everything_is_there` |
| 271 | Upgrades (3) | the quarter continues from where the export left it | `test_s25_upgrade::test_the_quarter_goes_on`<br>`test_s25_upgrade::test_the_rules_go_on_from_before`<br>`test_s25_upgrade::test_an_earlier_quarter_ends_here` |
| 272 | Upgrades (3) | A response completed before the export is repeated exactly as it was. | `test_s25_upgrade::test_answers_from_before_are_repeated_byte_for_byte` |
| 273 | Upgrades (3) | After such an import, `as_of` must also be at least the highest `day` the document records; earlier is `422 validation_failed`. | `test_s25_upgrade::test_as_of_starts_at_the_highest_day_of_the_document`<br>`test_s25_upgrade::test_the_quarter_goes_on`<br>`test_s25_upgrade::test_a_fresh_service` |
| 274 | Starting policy (3) | an upgrade is added only when rule 3 allows it to be added to the plan | `test_s14_starting_policy::test_random_fleets`<br>`test_s14_starting_policy::test_a_set_only_when_a_walk_adds_nothing` |
| 275 | Starting policy (3) | the version it moves to is the oldest that closes the exposure and that rule 3 allows | `test_s14_starting_policy::test_the_oldest_version_that_rule_3_allows`<br>`test_s14_starting_policy::test_random_fleets` |
| 276 | Starting policy (3) | An exposure that no such version closes is passed over. | `test_s14_starting_policy::test_a_set_only_when_a_walk_adds_nothing`<br>`test_s14_starting_policy::test_random_fleets` |
| 277 | Starting policy (3) | When a walk adds an upgrade, walk the list again. | `test_s14_starting_policy::test_an_upgrade_makes_room_for_an_earlier_one`<br>`test_s14_starting_policy::test_random_fleets` |
| 278 | Starting policy (3) | When a walk adds nothing, take the first exposure on the list that a set of upgrades of its deployment, which rule 3 allows to be added to the plan together, would close | `test_s14_starting_policy::test_the_heaviest_set_first`<br>`test_s14_starting_policy::test_a_set_only_when_a_walk_adds_nothing`<br>`test_s14_starting_policy::test_random_fleets` |
| 279 | Starting policy (3) | add such a set with the fewest upgrades and walk again | `test_s14_starting_policy::test_the_fewest_upgrades`<br>`test_s14_starting_policy::test_random_fleets`<br>`test_s34_tangled::test_the_policy_takes_the_fewest_of_dense_requirements` |
| 280 | Starting policy (3) | Stop when there is none. | `test_s14_starting_policy::test_random_fleets`<br>`test_quarters::test_default_quarter` |
| 281 | Amendments | POST /advisories/{advisory_id}/amendments (feed) → 200 {"advisory": {...}} | `test_s40_advisories::test_either_field_or_both`<br>`test_s04_contract::test_writes_by_caller` |
| 282 | Amendments | POST /advisories/{advisory_id}/withdrawal (feed) → 200 {"advisory": {...}} | `test_s40_advisories::test_a_withdrawal`<br>`test_s04_contract::test_writes_by_caller` |
| 283 | Amendments | An amendment carries `day` and at least one of `ranges` and `severity` | `test_s40_advisories::test_either_field_or_both`<br>`test_s40_advisories::test_what_an_amendment_may_hold` |
| 284 | Amendments | each as in §7 | `test_s06_bodies::test_bad_fields`<br>`test_s40_advisories::test_ranges_in_the_advisorys_ecosystem`<br>`test_s40_advisories::test_ten_ranges_and_both_ends_of_severity` |
| 285 | Amendments | From then on, the advisory has the new values. | `test_s40_advisories::test_either_field_or_both`<br>`test_s41_moments::test_an_amendment_opens_and_closes`<br>`test_s41_moments::test_random_moments` |
| 286 | Amendments | A withdrawal carries `day` only. | `test_s40_advisories::test_what_an_amendment_may_hold`<br>`test_s06_bodies::test_bodies_that_are_not_the_named_object` |
| 287 | Amendments | From then on, the advisory exposes nothing. | `test_s40_advisories::test_a_withdrawal`<br>`test_s41_moments::test_a_withdrawal_closes_for_good` |
| 288 | Amendments | Both take an `Idempotency-Key` as in §12. | `test_s40_advisories::test_retries`<br>`test_s40_advisories::test_rivals`<br>`test_s12_retries::test_key_lengths`<br>`test_s12_retries::test_fifty_copies_at_once` |
| 289 | Amendments | Amending, withdrawing or flagging (§7) a withdrawn advisory is `409 withdrawn`. | `test_s40_advisories::test_nothing_more_on_a_withdrawn_advisory`<br>`test_s04_contract::test_first_failure_is_the_response`<br>`test_s12_retries::test_fifty_rivals_one_wins` |
| 290 | Amendments | The advisory record shows its current `ranges` and `severity` | `test_s40_advisories::test_either_field_or_both`<br>`test_s41_moments::test_random_moments`<br>`test_s02_limits::test_full_volume` |
| 291 | Amendments | and always carries `amended_day` (the day of its last amendment, or `null`) | `test_s40_advisories::test_every_record_carries_both_days`<br>`test_s40_advisories::test_either_field_or_both`<br>`test_s25_upgrade::test_everything_is_there` |
| 292 | Amendments | and `withdrawn_day` (or `null`) | `test_s40_advisories::test_every_record_carries_both_days`<br>`test_s40_advisories::test_a_withdrawal`<br>`test_s25_upgrade::test_everything_is_there` |
| 293 | Exploits | A flag may carry `since`: the day from which the advisory has been exploited | `test_s40_advisories::test_since` |
| 294 | Exploits | an integer from 0 to the flag's `day` | `test_s40_advisories::test_since_out_of_bounds`<br>`test_s40_advisories::test_since_day_0`<br>`test_s06_bodies::test_bad_fields` |
| 295 | Exploits | Anything else is `422 validation_failed`. | `test_s40_advisories::test_since_out_of_bounds`<br>`test_s06_bodies::test_bad_fields` |
| 296 | Exploits | A `since` earlier than the advisory's `published_day` is `409 before_publication`. | `test_s40_advisories::test_since`<br>`test_s40_advisories::test_since_out_of_bounds`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 297 | Exploits | The advisory's `exploited_day` becomes `since` | `test_s40_advisories::test_since`<br>`test_s41_moments::test_exploited_since_earlier_days` |
| 298 | Exploits | without it, the flag's `day`, as in §7 | `test_s40_advisories::test_every_record_carries_both_days`<br>`test_s06_bodies::test_advisory_round_trip` |
| 299 | Moments | Requests are ordered by `day`, and requests with the same `day` by the order the service accepted them. | `test_s41_moments::test_every_scan_of_a_day_counts`<br>`test_s41_moments::test_a_late_scan_comes_after_every_request_of_its_day`<br>`test_s41_moments::test_random_moments` |
| 300 | Moments | A deployment runs, at a moment, what its last scan up to that moment reported. | `test_s41_moments::test_a_late_scan_between_two_others`<br>`test_s41_moments::test_a_late_scan_after_those_of_its_day_before_those_of_the_next`<br>`test_s41_moments::test_random_moments` |
| 301 | Moments | An advisory has, at a moment, the `ranges` and `severity` of its last amendment up to that moment, or those it was published with. | `test_s41_moments::test_a_late_scan_under_the_ranges_of_its_day`<br>`test_s41_moments::test_fix_by_follows_the_severity_of_the_day_read`<br>`test_s41_moments::test_random_moments` |
| 302 | Moments | It covers nothing before its publication | `test_s41_moments::test_a_late_scan_before_the_publication` |
| 303 | Moments | or after its withdrawal | `test_s41_moments::test_a_withdrawal_closes_for_good`<br>`test_s41_moments::test_opened_and_withdrawn_on_one_day` |
| 304 | Moments | An exposure of a deployment to an advisory runs from the moment rule 2 starts to hold until the moment it stops. | `test_s41_moments::test_an_amendment_opens_and_closes`<br>`test_s41_moments::test_an_amendment_that_still_covers`<br>`test_s41_moments::test_closed_and_opened_again_by_amendments_of_one_day`<br>`test_s41_moments::test_a_late_scan_joins_two`<br>`test_s41_moments::test_random_moments` |
| 305 | Moments | Its `opened_day` is the day of its first moment. | `test_s41_moments::test_a_late_scan_before_the_first`<br>`test_s41_moments::test_every_scan_of_a_day_counts`<br>`test_s41_moments::test_random_moments` |
| 306 | Moments | Rule 5 becomes: an exposure's `fix_by` is its `opened_day` plus the days §9 gives for the advisory's `severity` on the day read | `test_s41_moments::test_fix_by_follows_the_severity_of_the_day_read`<br>`test_s41_moments::test_fix_by_moves_across_today`<br>`test_s41_moments::test_the_last_day_is_not_overdue` |
| 307 | Moments | the highest accepted `day`, or `as_of` | `test_s41_moments::test_fix_by_moves_across_today`<br>`test_s41_moments::test_fix_by_follows_the_severity_of_the_day_read` |
| 308 | Moments | An open exposure is one that holds now. | `test_s41_moments::test_random_moments`<br>`test_s44_acceptances::test_not_exposed` |
| 309 | Moments | "Reading the past" shows each day as it is known now, including what a late scan received afterwards says about it. | `test_s41_moments::test_a_late_scan_between_two_others`<br>`test_s42_late_scans::test_past_days_of_everyone`<br>`test_s41_moments::test_the_package_and_via_after_a_late_scan`<br>`test_s41_moments::test_random_fleets` |
| 310 | Late scans | A scan's `day` may be up to 14 lower than the highest accepted `day`. | `test_s42_late_scans::test_fourteen_days_and_not_fifteen`<br>`test_s42_late_scans::test_before_day_fourteen`<br>`test_s42_late_scans::test_every_day_of_the_fifteen`<br>`test_s42_late_scans::test_days_far_apart` |
| 311 | Late scans | Any lower is `409 stale_time`. | `test_s42_late_scans::test_fourteen_days_and_not_fifteen`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 312 | Late scans | Every other request keeps §3's rule. | `test_s42_late_scans::test_every_other_request_keeps_its_rule`<br>`test_s06_bodies::test_days_never_go_back` |
| 313 | Late scans | A scan with a lower `day` than another scan of the same deployment changes what that deployment runs only until the later scan. | `test_s42_late_scans::test_the_answer_shows_what_runs_now`<br>`test_s41_moments::test_a_late_scan_between_two_others`<br>`test_s42_late_scans::test_many_at_once` |
| 314 | Late scans | `last_scan_day` is the highest `day` among the deployment's scans. | `test_s42_late_scans::test_the_answer_shows_what_runs_now`<br>`test_s42_late_scans::test_every_day_of_the_fifteen` |
| 315 | Known | `GET /exposures` and `GET /summary` also accept `known` together with `as_of` | `test_s43_known::test_from_as_of_to_the_highest_day`<br>`test_s43_known::test_every_day_as_it_was_known_at_the_end_of_every_day` |
| 316 | Known | a day from `as_of` up to the highest accepted `day` | `test_s43_known::test_from_as_of_to_the_highest_day`<br>`test_s43_known::test_the_highest_day_known_is_as_of_alone` |
| 317 | Known | Anything else, or `known` without `as_of`, is `422 validation_failed` | `test_s43_known::test_from_as_of_to_the_highest_day` |
| 318 | Known | checked after `as_of` | `test_s43_known::test_the_other_checks_come_first` |
| 319 | Known | With `known`, the response shows day `as_of` as the service knew it at the end of day `known` | `test_s43_known::test_every_day_as_it_was_known_at_the_end_of_every_day`<br>`test_s43_known::test_everything_learned_later`<br>`test_s43_known::test_pages_of_what_was_known`<br>`test_s02_limits::test_what_was_known_at_full_volume`<br>`test_s43_known::test_no_summary_outlives_a_change`<br>`test_s43_known::test_summaries_after_every_random_change` |
| 320 | Known | as if the only requests made were those it accepted before it first accepted a request with a `day` greater than `known` | `test_s43_known::test_any_request_of_a_later_day_ends_it`<br>`test_s43_known::test_a_refused_request_ends_nothing`<br>`test_s43_known::test_a_late_scan_was_not_known`<br>`test_s43_known::test_days_after_the_last_request_known`<br>`test_s43_known::test_no_summary_outlives_a_change`<br>`test_s43_known::test_summaries_after_every_random_change` |
| 321 | Accepted risk | POST /acceptances, team (own deployments), ops | `test_s44_acceptances::test_the_answer`<br>`test_s44_acceptances::test_not_found`<br>`test_s04_contract::test_writes_by_caller` |
| 322 | Accepted risk | → 201 {"acceptance": {"deployment_id": "d1", "advisory_id": "A1", "from": 12, "until": 40}} | `test_s44_acceptances::test_the_answer` |
| 323 | Accepted risk | `until` is a day, at least `day`. | `test_s44_acceptances::test_the_body`<br>`test_s06_bodies::test_bad_fields` |
| 324 | Accepted risk | An unknown deployment, or another team's to a team, is `404 not_found`. | `test_s44_acceptances::test_not_found`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 325 | Accepted risk | An advisory to which the deployment has no open exposure, including an unknown one, is `409 not_exposed`. | `test_s44_acceptances::test_not_exposed`<br>`test_s44_acceptances::test_exposures_that_a_late_scan_or_an_amendment_made`<br>`test_s04_contract::test_first_failure_is_the_response` |
| 326 | Accepted risk | An acceptance is idempotent as in §12. | `test_s44_acceptances::test_retries`<br>`test_s44_acceptances::test_many_at_once`<br>`test_s12_retries::test_a_repeat_returns_the_first_response` |
| 327 | Accepted risk | An exposure is **accepted** on a day when an acceptance of its deployment and advisory has `from` at most that day and `until` at least that day. | `test_s44_acceptances::test_the_first_and_the_last_day`<br>`test_s44_acceptances::test_one_that_closes_and_opens_again` |
| 328 | Accepted risk | Every exposure record carries `accepted_until`: the highest `until` among the acceptances covering the day read | `test_s44_acceptances::test_overlaps`<br>`test_s44_acceptances::test_a_shorter_one_after_a_longer_one`<br>`test_s41_moments::test_random_moments` |
| 329 | Accepted risk | or `null` | `test_s44_acceptances::test_the_first_and_the_last_day`<br>`test_s44_acceptances::test_overlaps` |
| 330 | Accepted risk | On a day it is accepted, an exposure is not `overdue` | `test_s44_acceptances::test_the_first_and_the_last_day`<br>`test_s44_acceptances::test_the_summary_counts`<br>`test_s26_dashboard::test_accepted_exposures` |
| 331 | Accepted risk | and its weight (§11) is 0 | `test_s44_acceptances::test_the_first_and_the_last_day`<br>`test_s44_acceptances::test_the_summary_counts` |
| 332 | Accepted risk | Rule 4 does not count an exposure accepted on the plan's day. | `test_s44_acceptances::test_rule_4_does_not_count_accepted_ones`<br>`test_s44_acceptances::test_one_of_two_accepted`<br>`test_s32_sets::test_random_fleets` |
| 333 | Failed upgrades | A team may fail to carry out an upgrade of a plan. The deployment then runs what it ran before | `test_s10_plans::test_a_plan_changes_nothing_but_the_day`<br>`test_s10_plans::test_random_fleets_match_the_model`<br>`test_quarters::test_default_quarter` |
| 334 | Failed upgrades | and the scanner reports a change only when there is one (§8) | `test_quarters::test_default_quarter` |
| 335 | Upgrades (4) | `POST /_test/import` also accepts a document exported by the stage-3 service. | `test_s25_upgrade::test_everything_is_there`<br>`test_s25_upgrade::test_a_fresh_service`<br>`test_s27_altered::test_the_same_document_written_anew` |
| 336 | Upgrades (4) | Its advisories were never amended or withdrawn | `test_s25_upgrade::test_everything_is_there` |
| 337 | Upgrades (4) | there are no acceptances | `test_s25_upgrade::test_everything_is_there`<br>`test_s25_upgrade::test_the_feed_goes_on_from_before` |
| 338 | Upgrades (4) | and the quarter continues from where the export left it | `test_s25_upgrade::test_the_quarter_goes_on`<br>`test_s25_upgrade::test_the_feed_goes_on_from_before`<br>`test_s25_upgrade::test_an_earlier_quarter_ends_here` |
| 339 | Upgrades (4) | A response completed before the export is repeated exactly as it was. | `test_s25_upgrade::test_answers_from_before_are_repeated_byte_for_byte` |
| 340 | Upgrades (4) | After such an import, a scan dated before the highest `day` the document records is `409 stale_time` | `test_s25_upgrade::test_no_scan_before_the_highest_day_of_the_document`<br>`test_s25_upgrade::test_through_every_stage` |
| 341 | Upgrades (4) | and `known` must also be at least that day; earlier is `422 validation_failed` | `test_s25_upgrade::test_as_of_starts_at_the_highest_day_of_the_document`<br>`test_s25_upgrade::test_the_quarter_goes_on`<br>`test_s25_upgrade::test_through_every_stage` |
| 342 | Starting policy (4) | The policy of stage 3 applies, with every open exposure accepted on the plan's day left off the list. | `test_s44_acceptances::test_the_starting_policy_leaves_them_off`<br>`test_s14_starting_policy::test_random_fleets`<br>`test_quarters::test_default_quarter` |

## Decisions where the text leaves room

Made by the coordinator: D1 to D11 for stage 1, D12 to D22 for stage 2, D23 to D38 for stage 3, D39 to D50
for stage 4.

- D1. Once the caller is known and allowed, the first response with a valid key is stored whatever it was, including a 404 for a path id and a 422 for the body. A repeat with the same path and body returns it. A stored key on another path or body is checked in §4 order: path ids, body, then `409 idempotency_key_reuse`. 401 and 403 store nothing. A missing or invalid key is a 422 at the body step and stores nothing. Checks: `test_refusals_are_repeated_after_the_cause_is_gone`, `test_a_401_or_403_uses_no_key`, `test_key_lengths`.
- D2. "The same body" means equal JSON values: member order and whitespace do not matter. Bodies that do not parse compare by bytes. Check: `test_a_repeat_returns_the_first_response`.
- D3. An integer is a JSON number written without fraction or exponent: `true`, `"3"`, `3.0` and `3e0` are 422. Member names are case-sensitive. A repeated member name is 422. Checks: `test_bad_fields`, `test_bodies_that_are_not_the_named_object`.
- D4. An unknown team in `POST /tokens` is 404 after the key and `stale_time` checks and before `token_taken`. In `GET /exposures` a bad `limit` or `after` (422) comes before an unknown `deployment_id` (404). Checks: `test_first_failure_is_the_response`, `test_unknown_team_comes_before_a_taken_token`, `test_bad_queries`.
- D5. `windows` and `ranges` keep the order given. Empty `teams` and `deployments` in a reset are accepted. Checks: `test_changes`, `test_advisory_round_trip`, `test_reset_accepts_empty_lists`.
- D6. An exposure stays the same while the deployment keeps running the package inside the advisory's ranges, even when the version changes. Check: `test_a_change_of_version_keeps_the_exposure`.
- D7. An unknown route is 404 `not_found`; a known route with another method is 405 `method_not_allowed`. Check: `test_unknown_route_and_method`.
- D8. The export carries a digest and still imports after a client parses and re-serialises it; anything altered, truncated or foreign is 422 and changes nothing. Checks: `test_import_restores_everything`, `test_the_same_document_written_anew`, `test_a_document_the_service_did_not_produce`.
- D9. A record reaches the kernel with `write` before the response; `fsync` runs in the background. Check: `test_every_answered_write_survives_a_kill`.
- D10. `/_test/` endpoints need no token and no key. Checks: `test_import_restores_everything`, every reset.
- D11. §3 says "an integer 0 or more" with no upper limit. The service accepts every day up to its 64-bit range and answers 422 beyond it. A recorded gap against the literal text. Check: `test_days_past_the_64_bit_range`.
- D12. wren's "a numeric identifier is newer than an alphanumeric one" and crane's "letters are older than `.`, which is older than `+`" are taken as written. Check: `test_the_order_of_chosen_versions`.
- D13. The 9-digit limit of a crane digit run counts written digits, zeros included. wren build metadata is not a number: `+007` is valid, a pre-release `-007` is 422. Check: `test_the_grammar`.
- D14. `"ecosystem": null`, `""` and other cases of the names are 422, in bodies and in the query. A package named once with `plain` and once without is listed twice. Checks: `test_bad_fields`, `test_bad_ecosystem_filters`.
- D15. Releasing the same version written another way is `409 already_released`, also when it is yanked; scanning a yanked release is accepted. Checks: `test_each_record_keeps_its_own_text`, `test_a_yank_leaves_the_rest_alone`.
- D16. `POST /freezes`: `from` below `day` or `until` below `from` is 422 at the body step; the 404 for the deployment comes after the key and `stale_time` checks. Feed and scanner get 403. Freezes may overlap. Checks: `test_bounds`, `test_first_failure_is_the_response`, `test_who_may_freeze`, `test_freezes_add_up`.
- D17. `POST /yanks`: 403 for everyone but the feed; `unknown_release` before `already_yanked`. The answer's `version` is the text as released and its `day` the yank's day. Checks: `test_writes_by_caller`, `test_a_yank_names_the_release_as_released`.
- D18. A freeze changes plans only. Check: `test_a_freeze_changes_plans_only`.
- D19. After a stage 1 import new answers carry `"ecosystem": "plain"`; a retry of a request completed before the export returns the stage 1 bytes. Checks: `test_everything_is_there`, `test_answers_from_before_are_repeated_byte_for_byte`.
- D20. `dashboard-error` is only for a token that is not the ops token, also one that stops being it before a refresh; a network failure shows its own message elsewhere. The figures always cover the whole fleet. Checks: `test_a_token_replaced_before_a_refresh`, `test_a_lost_connection_is_not_a_wrong_token`, `test_the_ecosystem_select`.
- D21. "A document the service did not produce" includes its own export with a member removed, set to null, spelled in other letters, given twice or added, at any depth, whether or not the decoded state would be the same. This holds for the stage 2 document and for a stage 1 document imported here. `stage-1/` accepts some of these edits and keeps that gap, because its folder is frozen. Checks: `test_s27_altered.py`, which generates the edits from the documents.
- D22. A JSON client may write the `24` of an export as `24.0`. §13 does not settle whether that is still the document the service produced, so an import may accept or refuse it. Not checked.
- D23. `as_of` is read like `limit`: decimal digits only, and empty is 422. Every 422 of the query comes before the 404 of a `deployment_id` parameter. The path id of `GET /deployments/{id}` comes first: an unknown deployment is 404 even with a bad `as_of`. Checks: `test_from_0_to_the_highest_accepted_day`, `test_the_other_checks_come_first`.
- D24. `requires: null`, more than 10 entries, the release's own package, a package named twice and any member besides `package` and `range`, so also `ecosystem`, are 422. Ranges keep the text they were published with. Checks: `test_bad_fields`, `test_its_own_package_and_a_package_twice`, `test_the_record_shows_what_was_sent`.
- D25. A requirement on a package the deployment does not run does not hold, so an upgrade to a release that needs an absent package is not allowed. A requirement already broken that is neither of nor on an upgraded package does not block a plan. Checks: `test_an_upgrade_whose_own_requirement_fails`, `test_requirements_already_broken`.
- D26. Packages that require each other in a ring with no top-level package above them have `via: []`. Check: `test_shapes`.
- D27. An exposure opened and closed on one day never shows for that day. One that closes and opens again on a day shows its new `opened_day` from that day on and the old one for the days before. Check: `test_closed_and_opened_again_on_one_day`.
- D28. A stage 1 document still imports. For both older formats `as_of` starts at the highest accepted `day` in the document, and that bound survives a later export, import and restart. Check: `test_as_of_starts_at_the_highest_day_of_the_document`.
- D29. Weights as of a day use the criticality at the end of that day. Teams may use `as_of` on what they may read now. Checks: `test_changes_show_from_their_day_on`, `test_a_team_reads_its_own_past`.
- D30. A set in rule 4 counts slots as a plan does: an upgrade that joins a slot already in the plan is free. Packages already upgraded stay as planned, and the set must satisfy rule 3 together with them. Checks: `test_a_set_joins_slots_already_in_the_plan`, `test_random_fleets`.
- D31. The starting policy may add any of several equally small sets. Checks accept each one: `starting_policy.check`. `test_the_policys_loss_with_the_other_smallest_sets` compares a quarter's loss with another choice.
- D32. "When a walk adds an upgrade, walk the list again": the walk goes on to the end of the list, and the next one starts again from the top. The stage 2 text, which still applies, says "the walk goes on to the end of the list". Checks: `test_s14_starting_policy`.
- D33. "The time limits don't move for either kind: under 1 s on every planted case, 600 ms at full volume. When time and completeness conflict, time wins." Other requests stay under 1 s meanwhile, and the same question gets the same plan. A slow plan is judged by the rules first. Its points on missed sets are replaced by D35. Checks: `test_plans_with_many_requirements`, `test_plans_at_full_volume`, `test_the_same_question_gets_the_same_plan`, `test_every_deployment_runs_its_own_versions`, `test_the_slowest_kinds_of_fleet`. The last two follow D36 and D37.
- D34. The starting policy is "a starting point, not a requirement" (§14). On dense fleets a set larger than the smallest, or a plan over 1 s, however long, is a known departure shown as `xfailed`; rules 3 and 4 still hold there, and every other difference from the policy fails. In whole quarters its every plan must use a smallest set. Checks: `test_the_policy_takes_the_fewest_of_dense_requirements`, `test_plans_with_many_requirements`, `test_quarters`.
- D35. "Must not miss, at any number of deployments: sets of up to 12 packages with up to 12 releases each. Also sets of 30 packages with up to 60 releases where all releases of a package require the same packages. Known departure from rule 4, measured and reported: sets of about 30 packages where each release requires different ones, with one deployment or many." Amended for fleets where all releases of a package require the same packages: "One deployment, or many that share a package list: sets of 30 packages with up to 60 releases must still be found. Many deployments with different lists: a set may be missed once the plan's allowance is spent. It is a known departure, measured and reported. Unchanged at any number of deployments: sets of up to 12 packages with up to 12 releases each must be found, rule 3 holds, and the time limits stand." The known departure now reads "with many deployments on different package lists, from about 25 packages"; with one deployment it was seen at 30. The departures show as `xfailed`; a broken rule 3 or a slow plan still fails. Checks: `test_dense_requirements`, `test_dense_requirements_on_many_deployments`, `test_a_planted_set_of_thirty`, `test_the_hardest_planted_sets`, `test_a_planted_set_for_many_deployments`, `test_every_deployment_runs_its_own_versions`, `test_a_planted_set_for_deployments_that_run_the_same`.
- D36. With 50 reads in flight: "Plans: under 1 s, as the specification says. Aim for 850 ms or less on the worst fleets, so that a slower machine has room. Reads during a plan: at most 300 ms. Reads with no plan running: no slower than before `057f132`." The second replaces an earlier target of 100 ms, which was the coordinator's own: §2 asks for 1 s. Amended in stage 4: a plan beside any mix of 50 reads stays under 1 s, aiming for 850 ms, and a read during a plan stays under 500 ms, where it was 300 ms. The reads are summaries of today, of a past day, of a past day as it was known then, of 50 different pairs of `as_of` and `known`, and of pairs never asked before, mixed with pages of exposures. The checks allow reads 500 ms beyond the test client's own delay, and print the plan's time for the aim of 850 ms. The last point compares two commits, so it is measured beside the suite. Checks: `test_every_deployment_runs_its_own_versions`, `test_the_slowest_kinds_of_fleet`.
- D37. For fleets found by a new search: "a fleet rejects the commit if its plan takes 1 s or more with 50 reads in flight, or over 750 ms alone. 600 ms remains the aim and the bar for the known lists." The lists are the reviewer's; the fleets of these checks are others of the same kinds, so 750 ms is their limit, and the times are printed for the aim. Checks: `test_every_deployment_runs_its_own_versions`, `test_the_slowest_kinds_of_fleet`.
- D38. On "sets of up to 12 packages with up to 12 releases each" (D35), two readings: the size of the set counts, or that of the deployments' package lists. Decided: "the literal reading: the size of the set counts." Amended, for packages with up to 12 releases each, in fleets of any size: "Sets of up to four: a miss rejects the commit. Sets of five to twelve where package lists hold more than 12 packages: a miss is a known departure, reported with the counts found and a note that they were only sampled. Package lists of up to 12 packages: every set size must still be found." "At 80 releases a missed pair is reported, not failed"; a missed single upgrade still fails. Sets of five are sampled on every tenth deployment of three fleets, those of six to twelve not at all: an exact search takes too long. Checks: `test_the_smallest_sets_are_found_first`, `test_sets_of_five_are_sampled`, `test_dense_requirements_on_many_deployments`, `test_the_smallest_sets_among_many_releases`.
- D39. State checks of a flag: `withdrawn`, then `already_exploited`, then `before_publication`. An amendment and a withdrawal have only `withdrawn`. All come after the key and `stale_time`. Publishing the id of a withdrawn advisory is `already_exists`. Checks: `test_nothing_more_on_a_withdrawn_advisory`, `test_since_out_of_bounds`, `test_first_failure_is_the_response`.
- D40. `since`, `ranges` or `severity` given as `null` is 422, and so is `since` above `day`. An amendment with neither `ranges` nor `severity`, or with any other field, is 422. Amended ranges are read in the advisory's ecosystem and shown as given. One that repeats the present values is accepted and sets `amended_day`. Checks: `test_what_an_amendment_may_hold`, `test_the_values_it_has_already`, `test_ranges_in_the_advisorys_ecosystem`, `test_bad_fields`.
- D41. The lowest day of a scan is the highest accepted day minus 14, included. The highest day never falls. The answer shows what the deployment runs now. `unknown_release` asks whether the version is released when the request arrives. `GET /deployments/{id}?as_of=` includes late scans. Checks: `test_fourteen_days_and_not_fifteen`, `test_the_answer_shows_what_runs_now`, `test_a_release_later_than_the_scan`.
- D42. A late scan of a day comes after every request of that day accepted before it, so every scan of a day matters. `opened_day` is worked out again from the first scan. An amendment under which the version stays covered does not reopen the exposure; one that stops covering it closes it. Checks: `test_a_late_scan_comes_after_every_request_of_its_day`, `test_every_scan_of_a_day_counts`, `test_an_amendment_that_still_covers`, `test_random_moments`.
- D43. `fix_by`, `overdue` and weight use the severity at the end of the day read. Checks: `test_fix_by_follows_the_severity_of_the_day_read`, `test_fix_by_moves_across_today`.
- D44. `known` is a cut in the order of acceptance, before the first accepted request of any kind with a higher `day`. `as_of` may be a day after the last request before the cut. `known` equal to the highest accepted day gives the same as `as_of` alone. It is read like `as_of`. `GET /deployments/{id}` treats it as any other parameter it does not know. Checks: `test_any_request_of_a_later_day_ends_it`, `test_days_after_the_last_request_known`, `test_the_highest_day_known_is_as_of_alone`, `test_a_deployment_takes_no_known`.
- D45. A document from stage 1, 2 or 3 sets a lower bound for scans (409) and `known` (422): the highest day in it. The lower bound on `as_of` (D28) is separate. All survive a later export, import and restart. Checks: `test_no_scan_before_the_highest_day_of_the_document`, `test_as_of_starts_at_the_highest_day_of_the_document`, `test_through_every_stage`.
- D46. An acceptance has exactly its four fields. The 404 of its deployment comes after the key and `stale_time`, then `not_exposed`. Feed and scanner get 403. An exposure already accepted can be accepted again, with any `until`. An acceptance also covers an exposure that closes and opens again. Checks: `test_the_body`, `test_not_found`, `test_a_shorter_one_after_a_longer_one`, `test_one_that_closes_and_opens_again`.
- D47. `open_exposures` and `exploited_open` count accepted exposures too. `overdue` does not, and they add 0 to `risk`. Check: `test_the_summary_counts`.
- D48. Every advisory record has `amended_day` and `withdrawn_day`, also in the answer to its publication. Answers completed before an import stay byte for byte as they were. Checks: `test_every_record_carries_both_days`, `test_answers_from_before_are_repeated_byte_for_byte`.
- D49. The bars of D35 to D38 for speed and for sets stay, and the same gaps stay known. A plan may use earlier plans and what the scans said since; the same history gives the same plan, also after an export, an import and a restart. Checks: `test_s34_tangled.py`, `test_the_memory_of_plans_survives`.
- D50. A number written another way (`1.0` against `1e0`) counts as a different body, which narrows D2. At least one of the two spellings is always invalid (D3), so no accepted request is affected. Not checked in either direction, as decided.
- §14 is not a requirement on the service. `EXPOSURE_POLICY=starting` makes it plan with that policy, and the checks start such a container from the same image.

## Open readings

- §9 does not say what an unknown or repeated query parameter does. Not checked.
