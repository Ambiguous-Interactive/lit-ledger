package api_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

type collectionListAPIResponse struct {
	Data []models.Collection `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type collectionAPIResponse struct {
	Data models.Collection `json:"data"`
}

type collectionBookListAPIResponse struct {
	Data []models.CollectionBook `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type collectionBookAPIResponse struct {
	Data models.CollectionBook `json:"data"`
}

func TestCollectionAPIsMembershipAuthorizationAndBookAssignment(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := defaultAuthTokenForTest(t, e)
	reader := seedBookAuthzPrincipal(t, database, "collections-reader@example.test")
	contributor := seedBookAuthzPrincipal(t, database, "collections-contributor@example.test")
	other := seedBookAuthzPrincipal(t, database, "collections-other@example.test")
	libraryA := seedBookAuthzLibrary(t, database, "Collections API A")
	libraryB := seedBookAuthzLibrary(t, database, "Collections API B")
	seedBookAuthzMembership(t, database, libraryA.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, contributor.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, libraryB.ID, other.UserID, models.InvitationRoleContributor)

	bookA := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryA.ID, Title: "Collection API Book A", Source: "manual"})
	bookA2 := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryA.ID, Title: "Collection API Book A2", Source: "manual"})
	bookB := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryB.ID, Title: "Collection API Book B", Source: "manual"})

	createBody := fmt.Sprintf(`{"libraryId":%d,"name":"Reader Denied"}`, libraryA.ID)
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/collections", createBody, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader create collection status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	createBody = fmt.Sprintf(`{"libraryId":%d,"name":"  Staff Picks  ","description":"  Front shelf  "}`, libraryA.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/collections", createBody, bearer(contributor.Token))
	if rec.Code != http.StatusCreated {
		t.Fatalf("contributor create collection status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var createResp collectionAPIResponse
	parseJSON(t, rec.Body, &createResp)
	collectionID := createResp.Data.ID
	if collectionID <= 0 || createResp.Data.LibraryID != libraryA.ID || createResp.Data.Name != "Staff Picks" ||
		createResp.Data.Description != "Front shelf" || createResp.Data.CreatedByUserID == nil ||
		*createResp.Data.CreatedByUserID != contributor.UserID {
		t.Fatalf("create collection response = %+v, want trimmed collection created by contributor", createResp.Data)
	}

	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/collections", createBody, bearer(contributor.Token))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate collection status = %d, want 409. body=%s", rec.Code, rec.Body.String())
	}

	createBody = fmt.Sprintf(`{"libraryId":%d,"name":"Cross Create"}`, libraryB.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/collections", createBody, bearer(contributor.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("contributor cross-library create status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collections?libraryId=%d&limit=20", libraryA.ID), "", bearer(reader.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("reader list collections status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var listResp collectionListAPIResponse
	parseJSON(t, rec.Body, &listResp)
	if listResp.Meta.Total != 1 || len(listResp.Data) != 1 || listResp.Data[0].ID != collectionID {
		t.Fatalf("reader list collections = %+v, want only created collection", listResp)
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collections?libraryId=%d&limit=20", libraryA.ID), "", bearer(other.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("non-member list collections status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	parseJSON(t, rec.Body, &listResp)
	if listResp.Meta.Total != 0 || len(listResp.Data) != 0 {
		t.Fatalf("non-member list collections = %+v, want empty", listResp)
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collections/detail?collectionId=%d", collectionID), "", bearer(reader.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("reader detail collection status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collections/detail?collectionId=%d", collectionID), "", bearer(other.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-member detail collection status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	updateBody := fmt.Sprintf(`{"collectionId":%d,"name":"Reader Denied Update"}`, collectionID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collections", updateBody, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader update collection status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	updateBody = fmt.Sprintf(`{"collectionId":%d,"name":"  Staff Picks Updated  ","description":"  "}`, collectionID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collections", updateBody, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor update collection status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var updateResp collectionAPIResponse
	parseJSON(t, rec.Body, &updateResp)
	if updateResp.Data.Name != "Staff Picks Updated" || updateResp.Data.Description != "" {
		t.Fatalf("update collection response = %+v, want trimmed name and cleared description", updateResp.Data)
	}

	adminCreateBody := fmt.Sprintf(`{"libraryId":%d,"name":"Hidden B"}`, libraryB.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/collections", adminCreateBody, bearer(adminToken))
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create B collection status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var bResp collectionAPIResponse
	parseJSON(t, rec.Body, &bResp)
	crossUpdateBody := fmt.Sprintf(`{"collectionId":%d,"name":"Cross Update"}`, bResp.Data.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collections", crossUpdateBody, bearer(contributor.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("contributor cross-library update status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	addBody := fmt.Sprintf(`{"collectionId":%d,"bookId":%d}`, collectionID, bookA)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collection-books", addBody, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader add collection book status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collection-books", addBody, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor add collection book status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var addResp collectionBookAPIResponse
	parseJSON(t, rec.Body, &addResp)
	if addResp.Data.CollectionID != collectionID || addResp.Data.BookID != bookA ||
		addResp.Data.AddedByUserID == nil || *addResp.Data.AddedByUserID != contributor.UserID {
		t.Fatalf("add collection book response = %+v, want contributor assignment", addResp.Data)
	}
	addBody = fmt.Sprintf(`{"collectionId":%d,"bookId":%d}`, collectionID, bookA2)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collection-books", addBody, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor add second collection book status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	addBody = fmt.Sprintf(`{"collectionId":%d,"bookId":%d}`, collectionID, bookB)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/collection-books", addBody, bearer(contributor.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("contributor add cross-library book status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collection-books?collectionId=%d&limit=20", collectionID), "", bearer(reader.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("reader list collection books status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var booksResp collectionBookListAPIResponse
	parseJSON(t, rec.Body, &booksResp)
	if booksResp.Meta.Total != 2 || len(booksResp.Data) != 2 || booksResp.Data[0].BookID != bookA || booksResp.Data[1].BookID != bookA2 {
		t.Fatalf("reader list collection books = %+v, want two same-library books", booksResp)
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collection-books?collectionId=%d&limit=20", collectionID), "", bearer(other.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-member list collection books status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/collection-books?collectionId=%d&bookId=%d", collectionID, bookA), "", bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader remove collection book status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/collection-books?collectionId=%d&bookId=%d", collectionID, bookA), "", bearer(contributor.Token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("contributor remove collection book status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/collections?collectionId=%d", collectionID), "", bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader delete collection status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/collections?collectionId=%d", collectionID), "", bearer(contributor.Token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("contributor delete collection status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/collections/detail?collectionId=%d", collectionID), "", bearer(reader.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("reader detail deleted collection status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}
