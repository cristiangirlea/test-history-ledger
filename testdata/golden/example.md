# Test History Ledger

## Summary

| Metric | Value |
| --- | --- |
| Runs | 2 |
| Attempts | 3 |
| Tests | 4 |
| Files ingested | 3 |
| Duplicate files ignored | 1 |
| Unreadable files | 0 |
| Attempt results: failed | 3 |
| Attempt results: passed | 5 |
| Attempt results: skipped | 2 |
| Attempt results: unknown | 0 |
| Pass rate | 0.6250 |
| Recovered on retry | 1 |

## Attempts

| Run | Attempt | Files ingested | Duplicate files ignored | Unreadable files | Failed | Passed | Skipped | Unknown |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| run-a | 1 | 1 | 1 | 0 | 2 | 1 | 1 | 0 |
| run-a | 2 | 1 | 0 | 0 | 1 | 1 | 0 | 0 |
| run-b | 1 | 1 | 0 | 0 | 0 | 3 | 1 | 0 |

## Tests

| Fingerprint | Suite | Class | Case | Params | Failed | Passed | Skipped | Unknown | Pass rate | Runs recovered on retry |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| @FP_ADDS_ITEM@ | checkout | shop.CartTest | adds\_item |  | 0 | 2 | 0 | 0 | 1.0000 | 0 |
| @FP_APPLIES_DISCOUNT@ | checkout | shop.CartTest | applies\_discount | code-SAVE10 | 1 | 2 | 0 | 0 | 0.6667 | 1 |
| @FP_LEGACY_EXPORT@ | checkout | shop.CartTest | legacy\_export |  | 0 | 0 | 2 | 0 | n/a | 0 |
| @FP_AUTHORIZES_CARD@ | checkout | shop.PaymentTest | authorizes\_card |  | 2 | 1 | 0 | 0 | 0.3333 | 0 |

## Attempt history

| Fingerprint | Run | Attempt | Status | Duration (s) | Occurrences | Run final status | Recovered on retry |
| --- | --- | --- | --- | --- | --- | --- | --- |
| @FP_ADDS_ITEM@ | run-a | 1 | passed | 0.010 | 1 | passed | no |
| @FP_ADDS_ITEM@ | run-b | 1 | passed | 0.011 | 1 | passed | no |
| @FP_APPLIES_DISCOUNT@ | run-a | 1 | failed | 0.250 | 1 | passed | yes |
| @FP_APPLIES_DISCOUNT@ | run-a | 2 | passed | 0.200 | 1 | passed | yes |
| @FP_APPLIES_DISCOUNT@ | run-b | 1 | passed | 0.240 | 1 | passed | no |
| @FP_LEGACY_EXPORT@ | run-a | 1 | skipped |  | 1 | skipped | no |
| @FP_LEGACY_EXPORT@ | run-b | 1 | skipped |  | 1 | skipped | no |
| @FP_AUTHORIZES_CARD@ | run-a | 1 | failed | 0.300 | 1 | failed | no |
| @FP_AUTHORIZES_CARD@ | run-a | 2 | failed | 0.310 | 1 | failed | no |
| @FP_AUTHORIZES_CARD@ | run-b | 1 | passed | 0.290 | 1 | passed | no |
