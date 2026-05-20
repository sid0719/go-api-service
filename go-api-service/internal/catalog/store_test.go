package catalog_test

import (
	"errors"
	"testing"

	"backend-assignment/internal/catalog"
)

func TestCreate_Success(t *testing.T) {
	s := catalog.NewStore()
	p, err := s.Create(catalog.CreateInput{
		Name:      "Widget A",
		SKU:       "SKU-001",
		ImageURLs: []string{"https://cdn.example.com/img-1.jpg"},
		VideoURLs: []string{"https://cdn.example.com/demo.mp4"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ID == "" {
		t.Error("expected non-empty ID")
	}
	if p.SKU != "SKU-001" {
		t.Errorf("want SKU-001, got %s", p.SKU)
	}
	if len(p.ImageURLs) != 1 {
		t.Errorf("want 1 image, got %d", len(p.ImageURLs))
	}
}

func TestCreate_DuplicateSKU(t *testing.T) {
	s := catalog.NewStore()
	in := catalog.CreateInput{Name: "A", SKU: "SKU-DUP"}
	s.Create(in)
	_, err := s.Create(in)
	if !errors.Is(err, catalog.ErrDuplicateSKU) {
		t.Fatalf("want ErrDuplicateSKU, got %v", err)
	}
}

func TestCreate_EmptyName(t *testing.T) {
	s := catalog.NewStore()
	_, err := s.Create(catalog.CreateInput{Name: "", SKU: "SKU-X"})
	if !errors.Is(err, catalog.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty name, got %v", err)
	}
}

func TestCreate_InvalidURL(t *testing.T) {
	s := catalog.NewStore()
	_, err := s.Create(catalog.CreateInput{
		Name:      "B",
		SKU:       "SKU-Y",
		ImageURLs: []string{"ftp://invalid.com/img.jpg"},
	})
	if !errors.Is(err, catalog.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for ftp URL, got %v", err)
	}
}

func TestCreate_TooManyURLs(t *testing.T) {
	s := catalog.NewStore()
	urls := make([]string, 21)
	for i := range urls {
		urls[i] = "https://cdn.example.com/img.jpg"
	}
	_, err := s.Create(catalog.CreateInput{Name: "C", SKU: "SKU-Z", ImageURLs: urls})
	if !errors.Is(err, catalog.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for >20 URLs, got %v", err)
	}
}

func TestList_PaginationNeverLoadsAllURLs(t *testing.T) {
	s := catalog.NewStore()
	// Create 50 products with 20 images each (1000 URLs total)
	for i := 0; i < 50; i++ {
		imgs := make([]string, 20)
		for j := range imgs {
			imgs[j] = "https://cdn.example.com/img.jpg"
		}
		s.Create(catalog.CreateInput{
			Name:      "Product",
			SKU:       "SKU-" + string(rune('A'+i)),
			ImageURLs: imgs,
		})
	}
	result := s.List(5, 0)
	if len(result.Products) != 5 {
		t.Errorf("want 5 products, got %d", len(result.Products))
	}
	// ProductSummary must not expose URL arrays
	for _, p := range result.Products {
		if p.ImageCount != 20 {
			t.Errorf("want image_count=20, got %d", p.ImageCount)
		}
		// ThumbnailURL is the only URL allowed in summary (first image)
		if p.ThumbnailURL == nil {
			t.Error("want non-nil thumbnail_url")
		}
	}
	if result.Total != 50 {
		t.Errorf("want total=50, got %d", result.Total)
	}
}

func TestGet_NotFound(t *testing.T) {
	s := catalog.NewStore()
	_, err := s.Get("does-not-exist")
	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestAddMedia_AppendsURLs(t *testing.T) {
	s := catalog.NewStore()
	p, _ := s.Create(catalog.CreateInput{Name: "D", SKU: "SKU-M"})

	updated, err := s.AddMedia(p.ID, catalog.AddMediaInput{
		ImageURLs: []string{"https://cdn.example.com/new.jpg"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(updated.ImageURLs) != 1 {
		t.Errorf("want 1 image after add, got %d", len(updated.ImageURLs))
	}
}

func TestAddMedia_EmptyBodyRejected(t *testing.T) {
	s := catalog.NewStore()
	p, _ := s.Create(catalog.CreateInput{Name: "E", SKU: "SKU-N"})
	_, err := s.AddMedia(p.ID, catalog.AddMediaInput{})
	if !errors.Is(err, catalog.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty body, got %v", err)
	}
}
