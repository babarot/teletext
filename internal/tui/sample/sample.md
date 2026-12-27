---
title: Sample
---

# Sample heading

This text shows what a setting changes. It has **bold**, *italic*, ~~struck~~, `code`, a [link](https://example.com), a note[^1] and <kbd>Ctrl</kbd>. The paragraph is long on purpose, so that you can see how wide the text is and where its lines wrap when the width, the alignment or the spacing changes.

- A list has marks
- [x] and tasks
  1. and lists in it

> A quote is set apart.

> [!NOTE]
> So is a note, with a color of its own.

Term
: What it means.

## Table

| Name | Value |
|:--|--:|
| Frame | 12 |
| Width | 345 |

## Code

```go
// a long line is wrapped, or cut at the edge
func Hello(name string) string { return "hello, " + name + ", this line is long enough to reach the edge of the screen" }
```

## Details

<details>
<summary>Closed at first</summary>

What is inside.

</details>

<details open>
<summary>Open at first</summary>

What is inside.

</details>

## Diagram

```mermaid
flowchart LR
  A[Read] --> B{Diagram?}
  B -->|yes| C[Draw]
```

## Image

![Hills below the sun](picture.svg)

## Math

The area is $\pi r^2$, and the sum is

$$
\sum_{k=1}^{n} k = \frac{n(n+1)}{2}
$$

---

## End

Only the notes come after this.

[^1]: At the end of the text.
