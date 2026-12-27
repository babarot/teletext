---
title: Finding a slow response
owner: docs-team
updated: 2026-12-20
tags: [guide, latency]
---

# An example: finding a slow response

One day after lunch, people wrote that the page with the orders was slow. This document shows how to get from there to the cause with kelp, in the order it was done. **The numbers and names are all made up** for the explanation.

The first thing is to narrow down when it became slow. A day of logs has about 1.2 million lines, and nobody finds anything by reading from the top. kelp reads several files in the order of time, so that records in files of their own, such as `web.log` and `db.log`, stand next to each other when they happened together.

次に、遅かった要求を1つ選び、
その要求が通った場所を順にたどります。The two files do not
have to use the same format.
どこで時間を使ったかが分かれば、直す場所も決まります。

<mark>Do not decide on a cause beforehand</mark>: in the end that is the shortest way.

## The whole way

```mermaid
flowchart LR
  A[Narrow down the time] --> B{Slow requests?}
  B -->|Yes| C[Choose one]
  B -->|No| D[Widen the range]
  C --> E[Follow it]
  D --> E
```

This is how the response time changed. It goes up from about 13:10.

![How the response time changed](images/latency.svg)

## The steps

### 1. Narrow down the time

`--since` and `--until` set the range that is read.

#### What to look at

- When it started to be slow
- Other work that started at the same time
  - Regular reports
  - A new version being rolled out
- Pages that were not slow

### 2. Choose one

1. Sort by response time, the longest first
2. Of the first ten, choose one that **many others are like**
3. Write down the number of the request

### 3. Follow it

Filter by the number of the request, and go to the next record with <kbd>n</kbd>.

## Saving a filter

A condition that is used often can have a name in the config file.

```toml
[filters.slow]
where = "duration_ms > 800 and path != '/health'"   # without the health checks
fields = ["time", "request_id", "path", "duration_ms", "db_ms", "cache"]
limit = 200
```

Written on the command line, it makes a rather long line.

```sh
# The ten slowest requests from 13:00 to 14:00
kelp web.log db.log --since 13:00 --until 14:00 --where "duration_ms > 800 and path != '/health'" --sort duration_ms --desc --limit 10 --format table
kelp web.log --request 7f3a
```

One of those it found was this record.

```json
{
  "time": "13:12:04.218",
  "path": "/orders",
  "duration_ms": 2314,
  "db_ms": 2190,
  "cache": false
}
```

Nearly all of the time went into reading data. To make the list, it read the orders one by one.

```go
// Read them together. More orders still take one query.
func (s *Store) Orders(ctx context.Context, ids []string) ([]Order, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.query(ctx, "SELECT id, total, created_at FROM orders WHERE id = ANY($1) ORDER BY created_at DESC", ids)
}
```

This is all that was changed.

```diff
-	for _, id := range ids {
-		orders = append(orders, s.Order(ctx, id))
-	}
+	orders, err := s.Orders(ctx, ids)
```

## What came of it

Before and after, compared under the same conditions.

| Page | Before | After | Change |
|:--|--:|--:|:-:|
| List of orders | 2,314 ms | 142 ms | −94% |
| One order | 188 ms | 171 ms | −9% |
| Search | 420 ms | 405 ms | −4% |

There were other candidates. What was found about them is worth keeping, so that the next one to look does not do it all again.

| Candidate | What was looked at | Result |
|:--|:--|:--|
| Regular reports | They start at 13:00 sharp, but it became slow at 13:10. Without them the response time was the same | Not it |
| A new version | It was rolled out by 13:08. The limit of the list had gone from `20` to `200` | **The cause** |
| Busy network | Other pages were as fast as ever at that time | Not it |

## What to watch out for

> [!NOTE]
> The times are those of the machine that wrote the log. Before putting logs of several machines together, look at how far their clocks are apart.

> [!TIP]
> With a name in the config, a filter is only `--filter slow` from then on.

> [!IMPORTANT]
> Without a number for each request, records in different files cannot be put together.

> [!WARNING]
> Without a range of time, all files are read to the end.

> [!CAUTION]
> Logs can have data about people in them. Look at what is in a file before sharing it.

> Someone who says that it is slow does not always say when, where and how much.

## Questions

<details>
<summary>What if the logs are not in one file?</summary>

Give all of them. `kelp logs/*.log` shows them together in the order of time.

</details>

<details open>
<summary>How do I tell whether it became slow or always was?</summary>

Compare it with the same time of the day before.

```sh
kelp web.log --since 13:00 --until 14:00 --compare yesterday
```

<details>
<summary>When there is no log of the day before</summary>

How long they are kept can be changed in [the config file](config.md#keeping).

</details>
</details>

## Before you finish

- [x] Wrote down when it became slow, and when it was fast again
- [x] Compared before and after under the same conditions
- [ ] Looked for other places written the same way
- [ ] Set a limit to notice it sooner next time

---

## See also

- [Install](install.md)
- [How times are lined up](design.md#how-times-are-lined-up)
- [First steps](guides/first-steps.md)
- [Writing filters (another site)](https://example.com/docs/kelp/filters)
