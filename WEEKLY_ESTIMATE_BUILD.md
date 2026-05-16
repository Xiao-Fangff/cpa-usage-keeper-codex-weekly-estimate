# Weekly Estimate Build

This fork is based on CPA Usage Keeper.

Upstream source:

- Repository: https://github.com/Willxup/cpa-usage-keeper
- Base commit: 3f67795, "Merge pull request #86 from Willxup/fix/openai-compatibility-base-url-display"

This build adds Codex weekly quota estimates in USD.

Main behavior:

- Reads Codex weekly quota percent and reset window from the existing quota check flow.
- Fetches official Codex daily workspace credits when available.
- Converts official credits to USD with `40 / 1000`, or `$0.04` per credit.
- Falls back to local Usage Keeper events plus saved model pricing when official credits are unavailable.
- Displays the weekly limit estimate in the Credentials page.

This repository preserves the upstream license and README files. Changes in this fork are limited to the weekly estimate feature and supporting tests/types.
