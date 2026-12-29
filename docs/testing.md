# Writing tests

What has made tests of teletext fail only on a busy Mac or in CI, or cost time to find out. `mise run test` runs all of them, with the race detector and coverage, on Linux and macOS in CI.

## Waiting

- Do not sleep and then take it that something has begun. Wait for a sign of it: a text on the screen, a file, a message on a channel. A busy machine may not have started it yet, and then the test looks too early, or stops something that was never there.
- Give what is to succeed a limit in minutes, as `stuckAfter` in `internal/app` and `patience` in `internal/picture` do. The limit only ends a test that hangs. One of a few seconds fails when the machine is slow and nothing is wrong.

## Programs in a terminal

- After a program has ended, look at what it wrote only once `code` or `ends` in `internal/app/program_test.go` has returned. They read the terminal to its end. That the process has ended does not mean that its last output was read, so a test that waits only for the process misses the last lines now and then.
- Build teletext with `-buildvcs=false` when a test starts it. The process that draws images refuses a viewer of another version, and a test binary has no commit in its version. Without the flag the program has one, and every image fails with `teletext was updated (start it again)`.
- Do not take any child of a program for the one you look for: tell it by its arguments, as `draws` in `internal/app/pictures_test.go` does. On Linux, Go starts a child of its own for a moment before the first real one, and its number is of no use a moment later.

## Time limits

- To find work that grows with the square of the input, compare a small input with one several times as large, as `grows` in `internal/doc/hard_test.go` does. A fixed limit that is right for your machine fails on a slower one, and one that is loose enough for CI may let the slow way pass. Work out first how much longer the right way takes: where that is already close to the square, as eight times is to sixteen, the comparison fails now and then, and a fixed limit far from both is better.
- What is to be quick for the reader, as within a frame of the screen, is held against a large piece of work on the same document, as `quick` in `internal/layout/hard_test.go` does. The time of a frame is no limit for a test: with the race detector and coverage, code can take fifty times as long, and CI is slower still.
- Where only a fixed limit will do, leave room for CI: at least four times what the test takes with the race detector and coverage. Measure the time of the processors (`used` in the same file) and not that of the clock, in a test that runs beside no other: it counts all that the test binary does.
- Put the slow way back once and see the test fail. If the input is too small or the limit too high, the test passes with both and protects nothing.

## The fake clock

Tests in `testing/synctest`, which are nearly all of `internal/tui`, have a clock that moves only when everything waits.

- Do not measure how long work takes in there: it is always zero. `testing.Benchmark` waits for a second to go by that never does, and goes on up to a billion rounds, which looks like a test that hangs. Measure outside of `synctest`.
- Use the `t` of the bubble, which is `x.t` in `in` and `begin` of `internal/tui`, and not the one outside. The context of the outer `t` is canceled only after the bubble has ended, so to wait for it hangs or panics, and that takes the other tests of the package down too. `t.Fatal` of the outer one adds an error about `FailNow` on a parent test that hides the real one.
- Give a loop that presses a key until a text appears a limit in presses. No time goes by in it, so if the text never comes, it runs until `go test` gives up on the whole package.

## Random actions

`TestSimulation` in `internal/tui` does things at random and checks the screen after each. A failure names its seed.

```sh
SIM=7 go test -run TestSimulation ./internal/tui    # seed 7 again
SIM=x200 go test -run TestSimulation ./internal/tui # seeds 1 to 200, instead of 30
```

- Do not draw random numbers in what runs in the background. Draw them before it starts, as `simulate` does for the delays. Goroutines take their numbers in any order, so the same seed would do something else each time, and a failure could not be repeated.

## Linux

Run the tests of a change that touches processes, terminals or files on Linux as well. Signals, shells and terminals differ there, and a test that passes on macOS can fail in CI for a real bug. With Docker, for the packages that changed:

```sh
go mod download
docker run --rm -v "$PWD:/src:ro" -v "$(go env GOMODCACHE):/go/pkg/mod:ro" -w /src \
  "golang:$(go list -m -f '{{.GoVersion}}')" go test -race ./internal/app
```

The image has the Go version of `go.mod`, as CI does.

## Fuzzing

```sh
go test -run '^$' -fuzz '^FuzzParse$' -fuzztime 1m -fuzzminimizetime 5x ./internal/doc
```

Always pass `-fuzzminimizetime 5x`. By default Go spends up to a minute on making each input of interest smaller. Meanwhile it shows `0/sec`, which looks as if it hangs, and few new inputs are tried.
