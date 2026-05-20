// cmd/seed/main.go — optional seed script
//
// Seeds the running server with N products (default 1 000), each with 10
// image URLs and 2 video URLs, to prove GET /products stays fast.
//
// Usage:
//
//	go run ./cmd/seed             # creates 1 000 products against localhost:8080
//	go run ./cmd/seed -n 5000 -addr http://localhost:8080
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
)

func main() {
	n := flag.Int("n", 1000, "number of products to create")
	addr := flag.String("addr", "http://localhost:8080", "server base URL")
	flag.Parse()

	client := &http.Client{Timeout: 10 * time.Second}
	start := time.Now()
	failures := 0

	for i := 1; i <= *n; i++ {
		sku := fmt.Sprintf("SKU-%06d", i)
		images := make([]string, 10)
		for j := range images {
			images[j] = fmt.Sprintf("https://cdn.example.com/products/%s/img-%d.jpg", sku, j+1)
		}
		videos := []string{
			fmt.Sprintf("https://cdn.example.com/products/%s/demo.mp4", sku),
			fmt.Sprintf("https://cdn.example.com/products/%s/walkthrough.mp4", sku),
		}

		body, _ := json.Marshal(map[string]any{
			"name":       fmt.Sprintf("Product %06d", i),
			"sku":        sku,
			"image_urls": images,
			"video_urls": videos,
		})

		resp, err := client.Post(*addr+"/products", "application/json", bytes.NewReader(body))
		if err != nil {
			log.Printf("product %d: request error: %v", i, err)
			failures++
			continue
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			log.Printf("product %d: unexpected status %d", i, resp.StatusCode)
			failures++
		}

		if i%100 == 0 {
			log.Printf("seeded %d / %d products (elapsed: %s)", i, *n, time.Since(start).Round(time.Millisecond))
		}
	}

	log.Printf("done: %d products in %s (%d failures)", *n, time.Since(start).Round(time.Millisecond), failures)

	// Benchmark the list endpoint
	benchStart := time.Now()
	resp, err := client.Get(*addr + "/products?limit=20&offset=0")
	if err != nil {
		log.Printf("benchmark GET /products: %v", err)
		return
	}
	resp.Body.Close()
	log.Printf("GET /products?limit=20 responded in %s (status %d)",
		time.Since(benchStart).Round(time.Microsecond), resp.StatusCode)
}
