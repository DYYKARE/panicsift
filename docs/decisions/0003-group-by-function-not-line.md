# 0003: Group by message and the top two code functions

**Decision:** a crash's group key is its kind, its messages with numbers and addresses replaced, and the function names of the first two frames from the program's code. File lines are shown but aren't part of the key.

**Why:** the same bug prints different indexes, addresses and goroutine IDs every time, and a deploy moves line numbers. Two frames tell a nil value in a shared helper apart by its caller, without splitting one bug by the route that reached it.

**Costs:** two different bugs in the same function with the same message count as one. Messages that differ in words, like two different names in quotes, are kept apart, while ones that differ only in digits are joined.
