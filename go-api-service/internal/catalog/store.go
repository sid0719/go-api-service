// Package catalog provides an in-memory product store.
//
// Design notes
// ------------
//   - Products are stored in a map keyed by generated ID (O(1) lookup).
//   - An insertion-ordered slice (s.order) is maintained separately so that
//     paginated list queries never touch the media URL slices — only the
//     summary fields are read.  This satisfies the "1 000 products × 10
//     images → GET /products?limit=20 must not load 10 000 URLs" requirement.
//   - A secondary SKU index (map[sku]id) enables O(1) duplicate detection.
//   - A single RWMutex protects all fields; the critical section for writes
//     (Create, AddMedia) is short.
package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Validation limits.
const (
	MaxURLLength    = 2048
	MaxURLsPerField = 20
)

// Sentinel errors for typed error handling in the HTTP layer.
var (
	ErrNotFound     = errors.New("product not found")
	ErrDuplicateSKU = errors.New("SKU already exists")
	ErrInvalidInput = errors.New("invalid input")
)

// Product is the canonical, fully-hydrated representation.
type Product struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	SKU       string    `json:"sku"`
	ImageURLs []string  `json:"image_urls"`
	VideoURLs []string  `json:"video_urls"`
	CreatedAt time.Time `json:"created_at"`
}

// ProductSummary is the lightweight representation used in list responses.
// image_urls and video_urls are deliberately absent — only counts are returned.
type ProductSummary struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	SKU          string    `json:"sku"`
	ImageCount   int       `json:"image_count"`
	VideoCount   int       `json:"video_count"`
	ThumbnailURL *string   `json:"thumbnail_url,omitempty"` // first image_url, if any
	CreatedAt    time.Time `json:"created_at"`
}

// Store holds all products in memory.
type Store struct {
	mu       sync.RWMutex
	products map[string]*Product // id → product
	skuIndex map[string]string   // sku → id  (for O(1) duplicate check)
	order    []string            // insertion order; used for stable pagination
	seq      int                 // monotonic counter for ID generation
}

// NewStore returns an initialised, ready-to-use Store.
func NewStore() *Store {
	return &Store{
		products: make(map[string]*Product),
		skuIndex: make(map[string]string),
	}
}

func (s *Store) nextID() string {
	s.seq++
	return fmt.Sprintf("prod_%07d", s.seq)
}

// validateURLs enforces scheme, length, and count constraints.
func validateURLs(label string, urls []string) error {
	if len(urls) > MaxURLsPerField {
		return fmt.Errorf("%w: %s may contain at most %d URLs, got %d",
			ErrInvalidInput, label, MaxURLsPerField, len(urls))
	}
	for i, raw := range urls {
		if len(raw) > MaxURLLength {
			return fmt.Errorf("%w: %s[%d] exceeds maximum length of %d characters",
				ErrInvalidInput, label, i, MaxURLLength)
		}
		parsed, err := url.ParseRequestURI(raw)
		if err != nil {
			return fmt.Errorf("%w: %s[%d] is not a valid URL: %s", ErrInvalidInput, label, i, err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return fmt.Errorf("%w: %s[%d] must use http or https (got %q)",
				ErrInvalidInput, label, i, parsed.Scheme)
		}
		if parsed.Host == "" {
			return fmt.Errorf("%w: %s[%d] must include a host", ErrInvalidInput, label, i)
		}
	}
	return nil
}

// CreateInput is the decoded request body for POST /products.
type CreateInput struct {
	Name      string   `json:"name"`
	SKU       string   `json:"sku"`
	ImageURLs []string `json:"image_urls"`
	VideoURLs []string `json:"video_urls"`
}

// Create validates and persists a new product, returning an immutable copy.
func (s *Store) Create(in CreateInput) (*Product, error) {
	name := strings.TrimSpace(in.Name)
	sku := strings.TrimSpace(in.SKU)

	if name == "" {
		return nil, fmt.Errorf("%w: name is required and must not be empty", ErrInvalidInput)
	}
	if sku == "" {
		return nil, fmt.Errorf("%w: sku is required and must not be empty", ErrInvalidInput)
	}

	images := orEmpty(in.ImageURLs)
	videos := orEmpty(in.VideoURLs)

	if err := validateURLs("image_urls", images); err != nil {
		return nil, err
	}
	if err := validateURLs("video_urls", videos); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, dup := s.skuIndex[sku]; dup {
		return nil, fmt.Errorf("%w: %q", ErrDuplicateSKU, sku)
	}

	id := s.nextID()
	p := &Product{
		ID:        id,
		Name:      name,
		SKU:       sku,
		ImageURLs: images,
		VideoURLs: videos,
		CreatedAt: time.Now().UTC(),
	}
	s.products[id] = p
	s.skuIndex[sku] = id
	s.order = append(s.order, id)

	return copyProduct(p), nil
}

// ListResult is the paginated response for GET /products.
type ListResult struct {
	Products []ProductSummary `json:"products"`
	Total    int              `json:"total"`
	Limit    int              `json:"limit"`
	Offset   int              `json:"offset"`
	HasMore  bool             `json:"has_more"`
}

// List returns a lightweight paginated list.
// Critically, it never dereferences media URL slices for products outside the
// requested page, and even for products on the page it only reads the slice
// length (not its contents), except for the optional thumbnail (index 0).
func (s *Store) List(limit, offset int) ListResult {
	s.mu.RLock()
	defer s.mu.RUnlock()

	total := len(s.order)

	if offset >= total {
		return ListResult{
			Products: []ProductSummary{},
			Total:    total,
			Limit:    limit,
			Offset:   offset,
			HasMore:  false,
		}
	}

	end := offset + limit
	if end > total {
		end = total
	}

	page := s.order[offset:end]
	summaries := make([]ProductSummary, 0, len(page))
	for _, id := range page {
		p := s.products[id]
		sum := ProductSummary{
			ID:         p.ID,
			Name:       p.Name,
			SKU:        p.SKU,
			ImageCount: len(p.ImageURLs),
			VideoCount: len(p.VideoURLs),
			CreatedAt:  p.CreatedAt,
		}
		if len(p.ImageURLs) > 0 {
			thumb := p.ImageURLs[0]
			sum.ThumbnailURL = &thumb
		}
		summaries = append(summaries, sum)
	}

	return ListResult{
		Products: summaries,
		Total:    total,
		Limit:    limit,
		Offset:   offset,
		HasMore:  end < total,
	}
}

// Get returns the full product (including all media URLs) for a detail page.
func (s *Store) Get(id string) (*Product, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.products[id]
	if !ok {
		return nil, ErrNotFound
	}
	return copyProduct(p), nil
}

// AddMediaInput is the decoded request body for POST /products/{id}/media.
type AddMediaInput struct {
	ImageURLs []string `json:"image_urls"`
	VideoURLs []string `json:"video_urls"`
}

// AddMedia appends new URLs to an existing product.
func (s *Store) AddMedia(id string, in AddMediaInput) (*Product, error) {
	images := orEmpty(in.ImageURLs)
	videos := orEmpty(in.VideoURLs)

	if len(images) == 0 && len(videos) == 0 {
		return nil, fmt.Errorf("%w: at least one of image_urls or video_urls must be provided",
			ErrInvalidInput)
	}
	if err := validateURLs("image_urls", images); err != nil {
		return nil, err
	}
	if err := validateURLs("video_urls", videos); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.products[id]
	if !ok {
		return nil, ErrNotFound
	}

	p.ImageURLs = append(p.ImageURLs, images...)
	p.VideoURLs = append(p.VideoURLs, videos...)

	return copyProduct(p), nil
}

// copyProduct returns a deep copy so callers cannot mutate stored state.
func copyProduct(p *Product) *Product {
	cp := *p
	cp.ImageURLs = make([]string, len(p.ImageURLs))
	copy(cp.ImageURLs, p.ImageURLs)
	cp.VideoURLs = make([]string, len(p.VideoURLs))
	copy(cp.VideoURLs, p.VideoURLs)
	return &cp
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
