# Tides

Twice a day the sea comes up the beach and goes back again. These pages tell why, and how to read a [tide table](harbor.md#reading-the-table) before you walk out on the sand.

## Where the water goes

The Moon pulls the near side of the Earth more than its center, and the center more than the far side. So the water rises on **both** sides.

```mermaid
flowchart LR
  moon([Moon]) --> near[Near side] --> high[High tide]
  moon --> far[Far side] --> high
  moon --> between[In between] --> low[Low tide]
```

How strong that is depends on the distance $d$ far more than on the mass $M$:

$$a = \frac{2 G M r}{d^3}$$

<details>
<summary>Why the Sun does less than the Moon</summary>

The Sun has 27 million times the mass of the Moon, but it is 390 times as far away. With the third power of the distance, it comes to a little less than half:

$$\frac{27 \times 10^6}{390^3} \approx 0.46$$

</details>

## When it is highest

| Moon | Tide | What you see |
|---|---|---|
| New or full | Spring tide | The water goes far up, and far out |
| Half | Neap tide | High and low are close together |

> [!TIP]
> High tide comes about 50 minutes later each day. See [the Moon](moon.md).
