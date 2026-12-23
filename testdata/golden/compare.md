# Test History Comparison

## Windows

| Window | Selected by | From | To | Runs | Runs without a time record | Run order |
| --- | --- | --- | --- | --- | --- | --- |
| baseline | runs | run-a | run-b | 2 | 0 | run-a, run-b |
| candidate | runs | run-c | run-d | 2 | 0 | run-c, run-d |

## Incomplete evidence

| Window | Runs with incomplete evidence | Unreadable files | Missing attempts |
| --- | --- | --- | --- |
| baseline | 0 | 0 | 0 |
| candidate | 0 | 0 | 0 |

## Summary

| Metric | Value |
| --- | --- |
| Minimum runs per window | 2 |
| Tests | 5 |
| regressed | 1 |
| improved | 0 |
| unchanged | 2 |
| insufficient\_data | 2 |

## Tests

Sequence shows one character per run of the window, in run order: P passed, R recovered on retry, F failed, S skipped, U unknown, . not present. Failed shows failed runs out of passed, recovered and failed runs.

| Fingerprint | Suite | Class | Case | Params | Change | Recovery change | Baseline coverage | Baseline sequence | Baseline failed | Baseline failure rate | Candidate coverage | Candidate sequence | Candidate failed | Candidate failure rate |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| @FP_ADDS_ITEM@ | checkout | shop.CartTest | adds\_item |  | unchanged | same | sufficient | PP | 0/2 | 0.0000 | sufficient | PP | 0/2 | 0.0000 |
| @FP_APPLIES_DISCOUNT@ | checkout | shop.CartTest | applies\_discount | code-SAVE10 | unchanged | same | sufficient | RP | 0/2 | 0.0000 | sufficient | RP | 0/2 | 0.0000 |
| @FP_LEGACY_EXPORT@ | checkout | shop.CartTest | legacy\_export |  | insufficient\_data | unknown | unknown | SS | 0/0 | n/a | unknown | SS | 0/0 | n/a |
| @FP_AUTHORIZES_CARD@ | checkout | shop.PaymentTest | authorizes\_card |  | regressed | same | sufficient | FP | 1/2 | 0.5000 | sufficient | FF | 2/2 | 1.0000 |
| @FP_REFUNDS_ORDER@ | checkout | shop.PaymentTest | refunds\_order |  | insufficient\_data | unknown | absent | .. | 0/0 | n/a | insufficient | .P | 0/1 | 0.0000 |
