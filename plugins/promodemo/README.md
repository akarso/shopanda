# promodemo

Reference plugin for custom catalog promotion rule types via `PromotionRules` registration.

## Rule types

| Type | Kind | Config | Behavior |
| --- | --- | --- | --- |
| `min_line_total` | catalog condition | `value` (minor units) | Matches when line total ≥ value |
| `line_bonus_percent` | catalog action | `percentage` (1–100) | Discount = line total × percentage / 100 |
| `promodemo.product_name` | rules-tree condition (PR-1981) | `operator` (`eq`, `neq`, `contains`, `not_contains`), `value` (text) | Line matches when the product name compares true (case-insensitive) |

## Enable

```yaml
plugins:
  promodemo:
    enabled: true
```

Register during plugin `Init` before pricing steps are constructed (same pattern as export/mail ports).

## Example promotion JSON

```json
{
  "conditions": {"type": "min_line_total", "value": 5000},
  "actions": {"type": "line_bonus_percent", "percentage": 5}
}
```

Core JSON rule types (`always`, `percentage`, etc.) remain unchanged; unknown types delegate to the evaluator registry when registered.

## Rules-tree condition (PR-1981)

`promodemo.product_name` shows how a plugin adds a condition type to the promotion rules tree with `Promotion().RegisterConditionType`. The core checks the operator and value and runs the tree; the handler only returns `in.Compare(in.Line.ProductName)`.

```json
{
  "conditions": {"type": "combine", "aggregator": "all", "value": true, "conditions": [
    {"type": "promodemo.product_name", "operator": "contains", "value": "boot"}
  ]},
  "actions": {"type": "percentage", "percentage": 10}
}
```
