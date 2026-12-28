# At the harbor

What to look at before you go out.

## Reading the table

| | Time | Height |
|---|---:|---:|
| Low | 03:12 | 0.6 m |
| High | 09:24 | 4.2 m |
| Low | 15:37 | 0.8 m |
| High | 21:49 | 4.0 m |

The heights are above the zero of the chart, and not above the sand you stand on.

## How fast it rises

In the first hour the water rises by a twelfth of the whole way, then by two, three, three, two and one:

```python
def height(low, high, hour):
    """The height of the water, so many hours after low tide."""
    twelfths = sum([1, 2, 3, 3, 2, 1][:hour])
    return low + (high - low) * twelfths / 12
```

## Before you walk out

- [x] Look up when low tide is
- [x] Tell somebody where you go
- [ ] Turn back before the tide does

> [!WARNING]
> In the third hour the water comes in fastest.
