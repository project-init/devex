package main

import (
	"fmt"
	"os"
	"sync"
)

type counter struct {
	mu sync.Mutex
	n  int
}

func copyLock(c counter) int { // copylocks: passes a lock by value
	return c.n
}

func main() {
	os.Remove("/tmp/missing") // unchecked error

	fmt.Printf("%d\n", "text") // printf mismatch

	var p *counter
	if p == nil {
		fmt.Println(p.n) // nil dereference
	}

	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fmt.Println(i) // loop variable captured (pre-1.22 semantics)
		}()
	}
	wg.Wait()
	copyLock(counter{})
}
