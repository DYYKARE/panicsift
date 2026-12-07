// Command crashkinds crashes in the way its first argument names, to
// produce real Go runtime output for each kind of crash.
package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

type user struct{ name string }

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: crashkinds nil|repanic|deadlock|stackoverflow|wait")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "nil":
		var u *user
		fmt.Println(u.name)
	case "repanic":
		defer func() {
			r := recover()
			panic(fmt.Sprint("cleanup failed after: ", r))
		}()
		panic("first failure")
	case "deadlock":
		var wg sync.WaitGroup
		wg.Add(1)
		wg.Wait()
	case "stackoverflow":
		debug.SetMaxStack(1 << 16)
		var f func(int) int
		f = func(n int) int { return f(n+1) + 1 }
		f(0)
	case "wait":
		// Waits to be sent SIGQUIT, which prints every goroutine.
		fmt.Println("waiting")
		time.Sleep(time.Minute)
	}
}
