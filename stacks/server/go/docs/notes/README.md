# Notes

One file per handoff: `docs/notes/<area>/<yyyy-mm-dd>-<topic>.md`. A task
ends by adding one new file in its area's folder. It never edits an older
note or another area's notes. So two branches never touch the same notes
file, and notes never conflict in a merge or in the train.

The next agent in an area reads only the newest file in its folder:

```sh
ls docs/notes/<area>/ | tail -n 1
```

`<area>` is the area of `ownership.txt` the task worked in (or a short name
of your own when there is no ownership file). `<topic>` is a few lower case
words with dashes, often the branch name.

## A handoff note

```markdown
# <date> <branch>: <short title>

What landed:
- ...

What is left, as small numbered tasks:
1. ...
2. ...

Choices made, and why:
- ...

bin/task check-slice: all steps passed (<duration>; tests of <n> of <m> packages)
```

Keep it short: the reader has a small budget. Say what is true now, not the
story of how it got there.
