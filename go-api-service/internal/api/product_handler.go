package api

import (
	"errors"
	"net/http"
	"strconv"

	"backend-assignment/internal/catalog"
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

// handleCreateProduct processes POST /products.
//
// Returns 201 Created with the full product on success.
// Returns 409 Conflict for a duplicate SKU.
// Returns 400 Bad Request for validation failures.
func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in catalog.CreateInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON",
			"request body must be valid JSON: "+err.Error())
		return
	}

	p, err := s.store.Create(in)
	if err != nil {
		switch {
		case errors.Is(err, catalog.ErrDuplicateSKU):
			writeError(w, http.StatusConflict, "DUPLICATE_SKU", err.Error())
		case errors.Is(err, catalog.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "unexpected error")
		}
		return
	}

	writeJSON(w, http.StatusCreated, envelope{"product": p})
}

// handleListProducts processes GET /products.
//
// Query parameters:
//
//	limit  – max items per page (default 20, max 100)
//	offset – number of items to skip (default 0)
//
// The response uses ProductSummary (no media URL arrays) so that listing
// 1 000+ products never serialises thousands of URL strings.
func (s *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	limit := defaultLimit
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			writeError(w, http.StatusBadRequest, "INVALID_PARAM",
				"limit must be a positive integer")
			return
		}
		if v > maxLimit {
			v = maxLimit
		}
		limit = v
	}

	offset := 0
	if raw := q.Get("offset"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "INVALID_PARAM",
				"offset must be a non-negative integer")
			return
		}
		offset = v
	}

	result := s.store.List(limit, offset)
	writeJSON(w, http.StatusOK, result)
}

// handleGetProduct processes GET /products/{id}.
//
// Returns the full product including all image_urls and video_urls.
// Returns 404 Not Found when the id is unknown.
func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	p, err := s.store.Get(id)
	if err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND",
				"no product found with id "+id)
			return
		}
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "unexpected error")
		return
	}

	writeJSON(w, http.StatusOK, envelope{"product": p})
}

// handleAddMedia processes POST /products/{id}/media.
//
// Appends the provided URL lists to the product.
// Returns 400 if both arrays are absent or empty.
// Returns 404 if the product id is unknown.
func (s *Server) handleAddMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var in catalog.AddMediaInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON",
			"request body must be valid JSON: "+err.Error())
		return
	}

	p, err := s.store.AddMedia(id, in)
	if err != nil {
		switch {
		case errors.Is(err, catalog.ErrNotFound):
			writeError(w, http.StatusNotFound, "NOT_FOUND",
				"no product found with id "+id)
		case errors.Is(err, catalog.ErrInvalidInput):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "unexpected error")
		}
		return
	}

	writeJSON(w, http.StatusOK, envelope{"product": p})
}
