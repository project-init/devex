package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

type counter struct {
	mu sync.Mutex
	n  int
}

func read(c *counter) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func main() {
	if err := os.Remove("/tmp/missing"); err != nil {
		fmt.Println("remove:", err)
	}
	var b strings.Builder
	b.WriteString("ignored error that cannot happen")
	fmt.Printf("%d %s\n", 1, b.String())

	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			fmt.Println(i)
		}(i)
	}
	wg.Wait()
	fmt.Println(read(&counter{}))
}
