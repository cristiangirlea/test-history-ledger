# Test History Trend

## Window

| Metric | Value |
| --- | --- |
| Maximum runs | 20 |
| Runs available | 3 |
| Runs considered | 3 |
| Run order | run-a, run-b, run-c |
| Runs with incomplete evidence | 0 |
| Unreadable files | 0 |
| Missing attempts | 0 |

## Summary

| Trend | Tests |
| --- | --- |
| recurring\_failure | 1 |
| recurring\_recovery | 1 |
| failed\_once | 0 |
| recovered\_once | 0 |
| stable\_pass | 1 |
| no\_signal | 1 |

## Tests

Sequence shows one character per considered run, in run order: P passed, R recovered on retry, F failed, S skipped, U unknown, . not present.

| Fingerprint | Suite | Class | Case | Params | Trend | Sequence | Runs present | Passed | Recovered | Failed | Skipped | Unknown |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| @FP_ADDS_ITEM@ | checkout | shop.CartTest | adds\_item |  | stable\_pass | PPP | 3 | 3 | 0 | 0 | 0 | 0 |
| @FP_APPLIES_DISCOUNT@ | checkout | shop.CartTest | applies\_discount | code-SAVE10 | recurring\_recovery | RPR | 3 | 1 | 2 | 0 | 0 | 0 |
| @FP_LEGACY_EXPORT@ | checkout | shop.CartTest | legacy\_export |  | no\_signal | SSS | 3 | 0 | 0 | 0 | 3 | 0 |
| @FP_AUTHORIZES_CARD@ | checkout | shop.PaymentTest | authorizes\_card |  | recurring\_failure | FPF | 3 | 1 | 0 | 2 | 0 | 0 |
