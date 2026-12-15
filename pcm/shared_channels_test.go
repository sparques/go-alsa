package pcm

import (
	"sync"
	"testing"
)

func TestSharedChannelClaims(t *testing.T) {
	claims, err := newSharedChannelClaims(8)
	if err != nil {
		t.Fatal(err)
	}
	if err := claims.claim(1, 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := claims.claim(2, 4, 2); err == nil {
		t.Fatal("overlapping claim succeeded")
	}
	if owner, _ := claims.owner(5); owner != 0 {
		t.Fatalf("failed claim partially reserved channel 5 for %d", owner)
	}
	if err := claims.claim(1, 3, 2); err != nil {
		t.Fatalf("same-client overlap failed: %v", err)
	}
	if released := claims.release(1); released != 3 {
		t.Fatalf("released = %d; want 3", released)
	}
	if err := claims.claim(2, 2, 4); err != nil {
		t.Fatalf("claim after release: %v", err)
	}
}

func TestSharedChannelClaimsConcurrent(t *testing.T) {
	claims, _ := newSharedChannelClaims(2)
	start := make(chan struct{})
	results := make(chan uint64, 2)
	var wait sync.WaitGroup
	for client := uint64(1); client <= 2; client++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			if claims.claim(client, 0, 2) == nil {
				results <- client
			}
		}()
	}
	close(start)
	wait.Wait()
	close(results)
	winners := 0
	for client := range results {
		winners++
		for channel := 0; channel < 2; channel++ {
			if owner, _ := claims.owner(channel); owner != client {
				t.Fatalf("channel %d owner = %d; winner %d", channel, owner, client)
			}
		}
	}
	if winners != 1 {
		t.Fatalf("successful claims = %d; want 1", winners)
	}
}

func TestSharedChannelClaimsValidation(t *testing.T) {
	if _, err := newSharedChannelClaims(0); err == nil {
		t.Fatal("zero channels accepted")
	}
	claims, _ := newSharedChannelClaims(2)
	for _, test := range []struct {
		client uint64
		first  int
		count  int
	}{{0, 0, 1}, {1, -1, 1}, {1, 0, 0}, {1, 1, 2}} {
		if err := claims.claim(test.client, test.first, test.count); err == nil {
			t.Fatalf("claim(%d, %d, %d) succeeded", test.client, test.first, test.count)
		}
	}
}
