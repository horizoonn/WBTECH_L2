package main

import (
	"fmt"
	"time"
)

func Or(channels ...<-chan interface{}) <-chan interface{} {
	switch len(channels) {
	case 0:
		return nil
	case 1:
		return channels[0]
	case 2:
		out := make(chan interface{})
		a, b := channels[0], channels[1]
		go func() {
			defer close(out)
			select {
			case <-a:
			case <-b:
			}
		}()
		return out
	default:
		mid := len(channels) / 2
		return Or(Or(channels[:mid]...), Or(channels[mid:]...))
	}
}

func main() {
	sig := func(after time.Duration) <-chan interface{} {
		c := make(chan interface{})
		go func() {
			defer close(c)
			time.Sleep(after)
		}()
		return c
	}

	start := time.Now()
	<-Or(
		sig(2*time.Hour),
		sig(5*time.Minute),
		sig(1*time.Second),
		sig(1*time.Hour),
		sig(1*time.Minute),
	)
	fmt.Printf("done after %v", time.Since(start))
}
