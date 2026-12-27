---
title: Blocks
tags: [a, b]
---

# Every kind of block 見出し

A paragraph with **bold**, *italic*, `code`, ~~gone~~, <kbd>Ctrl</kbd>+<kbd>C</kbd>, <mark>marked</mark>, x<sup>2</sup>, H<sub>2</sub>O, a<sup>Q,2</sup> and a [link](https://example.com/a/long/address).[^one]

日本語の文章は、句読点や「かぎ括弧」を行の先頭や末尾に置かないように折り返します。小さい「っ」や長音の「ー」も同じです。Latin words stay whole, even in Japanese text, and incomprehensibilities is a long one.<br>改行のあとの文です。

## Lists

- one
- two
  - nested, and long enough to go on to a second row when it is narrow
  - [x] done
  - [ ] not done
- three

3. third

   A second paragraph of it.

4. fourth

### Quotes ###

> A quote that is long enough to be broken into more rows than one.
>
> > And one in it.

> [!WARNING]
> Mind the gap.

## Code

```go
func Hello(name string) string { return "hello, " + name + "\t日本語の文字列" }

// 	tab
```

```diff
-old
+new
```

## Tables

| Name | Number | What it is |
|:--|--:|:-:|
| 注文の一覧 | 2,314 ms | `code` and more text than there is room for |
| b | 1 | [link](b.md) |

| a | b | c | d | e | f | g | h |
|---|---|---|---|---|---|---|---|
| 1 | 2 | 3 | 4 | 5 | 6 | long words here | 8 |

## Details

<details>
<summary>Closed <b>summary</b></summary>

Hidden text.[^two]

</details>

<details open>
<summary>Open summary</summary>

Text in it.

- item

</details>

Term
: What it means, in some more words than fit on one row.

<div align="center">

centered

![A picture](a.png)

</div>

---

A badge ![build](build.svg) in a line, math $x^2$ and

```mermaid
flowchart LR
```

[^two]: The second note.
[^one]: The first note, which is
    long enough for two rows.
[^none]: Nothing refers to this.
