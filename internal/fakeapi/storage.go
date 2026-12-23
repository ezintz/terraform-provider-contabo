package fakeapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// ObjectStorage is one storage of the stand-in, with what was last asked of it.
type ObjectStorage struct {
	contabo.ObjectStorageResponse

	UsedSpaceTB     float64
	NumberOfObjects int64

	Ordered       *contabo.CreateObjectStorageRequest  // nil when a test put it in place
	Resized       *contabo.UpgradeObjectStorageRequest // the last one; nil when there was none
	Cancellations int                                  // accepted ones

	// next are the states the storage passes through, one per look at it.
	next []objectStorageStep
}

type objectStorageStep struct {
	status contabo.ObjectStorageResponseStatus
	space  float64
}

type objectStorageCredential struct {
	contabo.CredentialData
	id     int64
	userID string
}

// Object storage, its credentials and the data centres.
type storageState struct {
	byID        map[string]*ObjectStorage
	order       []string
	credentials []objectStorageCredential
	centers     []contabo.DataCenterResponse
	stalled     bool
	failNext    contabo.ObjectStorageResponseStatus
	keys        int
}

// AddObjectStorage puts a storage in place as if it had been ordered in the
// customer panel. region is the short name, for example "EU".
func (s *Server) AddObjectStorage(name, region string, spaceTB float64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newObjectStorage(name, region, spaceTB).ObjectStorageId
}

// RemoveObjectStorage makes a storage disappear, as at the end of its term.
func (s *Server) RemoveObjectStorage(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.storage.byID, id)
	s.storage.order = slices.DeleteFunc(s.storage.order, func(other string) bool { return other == id })
}

// ObjectStorage returns a copy of what Contabo holds; ok is false when there is
// no such storage.
func (s *Server) ObjectStorage(id string) (storage ObjectStorage, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found := s.storage.byID[id]; found != nil {
		return *found, true
	}
	return ObjectStorage{}, false
}

// ChangeObjectStorage changes a storage behind the provider's back, for example
// the way automatic growth does.
func (s *Server) ChangeObjectStorage(id string, change func(*ObjectStorage)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s.storage.byID[id])
}

// StallObjectStorages keeps orders and resizes from ever being finished.
func (s *Server) StallObjectStorages(stalled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storage.stalled = stalled
}

// FailNextObjectStorage lets the next order end in the given status.
func (s *Server) FailNextObjectStorage(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storage.failNext = contabo.ObjectStorageResponseStatus(status)
}

// AddObjectStorageCredential gives a user keys for a storage. The id is chosen
// by the caller, so that a test can use a large one.
func (s *Server) AddObjectStorageCredential(userID, storageID string, id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	storage := s.storage.byID[storageID]
	s.storage.credentials = append(s.storage.credentials, objectStorageCredential{
		id: id, userID: userID,
		CredentialData: contabo.CredentialData{
			AccessKey: fmt.Sprintf("access-%d", id), SecretKey: s.newStorageSecretKey(),
			ObjectStorageId: storageID, DisplayName: storage.DisplayName, Region: storage.Region,
			TenantId: tenantID, CustomerId: customerID,
		},
	})
}

func (s *Server) RemoveObjectStorageCredential(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.storage.credentials = slices.DeleteFunc(s.storage.credentials, func(c objectStorageCredential) bool { return c.id == id })
}

// ObjectStorageSecretKey is the secret key valid now.
func (s *Server) ObjectStorageSecretKey(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, credential := range s.storage.credentials {
		if credential.id == id {
			return credential.SecretKey
		}
	}
	return ""
}

func (s *Server) newStorageSecretKey() string {
	s.storage.keys++
	return fmt.Sprintf("secret-%d", s.storage.keys)
}

// answer is the credential as Contabo sends it, with an id the client's own
// type could not hold.
func (c objectStorageCredential) answer() map[string]any {
	return map[string]any{
		"credentialId": c.id, "accessKey": c.AccessKey, "secretKey": c.SecretKey,
		"objectStorageId": c.ObjectStorageId, "displayName": c.DisplayName, "region": c.Region,
		"tenantId": c.TenantId, "customerId": c.CustomerId,
	}
}

func (s *Server) newObjectStorage(name, region string, spaceTB float64) *ObjectStorage {
	id := uuid.NewString()
	if name == "" {
		name = "Object storage " + id[:8]
	}
	storage := &ObjectStorage{ObjectStorageResponse: contabo.ObjectStorageResponse{
		ObjectStorageId: id, DisplayName: name, TotalPurchasedSpaceTB: spaceTB,
		AutoScaling: contabo.AutoScalingTypeResponse{State: contabo.AutoScalingTypeResponseStateDisabled},
		Status:      contabo.ObjectStorageResponseStatusREADY,
		CreatedDate: now, S3TenantId: strings.ReplaceAll(id, "-", ""), TenantId: tenantID, CustomerId: customerID,
		// The description demands a date also for a storage that is not
		// cancelled. The zero CancelDate goes out as 0001-01-01, the only
		// value it allows that cannot be mistaken for a real one.
	}}
	for _, center := range s.storage.centers {
		if center.RegionSlug == region {
			storage.Region, storage.DataCenter, storage.S3Url = center.RegionName, center.Name, center.S3Url
			break
		}
	}
	s.storage.byID[id] = storage
	s.storage.order = append(s.storage.order, id)
	return storage
}

func (s *Server) storageRegionName(slug string) string {
	for _, center := range s.storage.centers {
		if center.RegionSlug == slug {
			return center.RegionName
		}
	}
	return ""
}

func (s *Server) storageRoutes() {
	s.storage.byID = map[string]*ObjectStorage{}
	center := func(slug, name, regionSlug, regionName, s3URL string, capabilities ...contabo.DataCenterResponseCapabilities) contabo.DataCenterResponse {
		return contabo.DataCenterResponse{
			Slug: slug, Name: name, RegionSlug: regionSlug, RegionName: regionName, S3Url: s3URL,
			Capabilities: capabilities, TenantId: tenantID, CustomerId: customerID,
		}
	}
	s.storage.centers = []contabo.DataCenterResponse{
		center("EU1", "European Union 1", "EU", "European Union", "eu1-s3.contabo.com", "VPS", "VDS"),
		center("EU2", "European Union 2", "EU", "European Union", "eu2-s3.contabo.com", "VPS", "Object-Storage", "Private-Networking"),
		center("US-central1", "United States (Central) 1", "US-central", "United States (Central)", "usc1-s3.contabo.com", "VPS", "Object-Storage"),
		center("SIN1", "Asia (Singapore) 1", "SIN", "Asia (Singapore)", "sin1-s3.contabo.com", "Object-Storage"),
	}

	s.mux.HandleFunc("GET /v1/data-centers", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		found := storageMatching(s.storage.centers, func(c contabo.DataCenterResponse) bool {
			return matchesStorageFilter(query.Get("slug"), c.Slug) && matchesStorageFilter(query.Get("name"), c.Name) &&
				matchesStorageFilter(query.Get("regionSlug"), c.RegionSlug) && matchesStorageFilter(query.Get("regionName"), c.RegionName)
		})
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("GET /v1/object-storages", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var all []contabo.ObjectStorageResponse
		for _, id := range s.storage.order {
			all = append(all, s.storage.byID[id].ObjectStorageResponse)
		}
		found := storageMatching(all, func(o contabo.ObjectStorageResponse) bool {
			return matchesStorageFilter(query.Get("displayName"), o.DisplayName) && matchesStorageFilter(query.Get("dataCenterName"), o.DataCenter) &&
				matchesStorageFilter(query.Get("s3TenantId"), o.S3TenantId) && matchesStorageFilter(s.storageRegionName(query.Get("region")), o.Region)
		})
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/object-storages", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateObjectStorageRequest](r)
		region := s.storageRegionName(body.Region)
		if region == "" {
			writeError(w, http.StatusBadRequest, "unknown region "+body.Region)
			return
		}
		for _, other := range s.storage.byID {
			if other.Region == region {
				writeError(w, http.StatusConflict, "You can only buy one object storage per location")
				return
			}
		}
		name := ""
		if body.DisplayName != nil {
			name = *body.DisplayName
		}
		storage := s.newObjectStorage(name, body.Region, body.TotalPurchasedSpaceTB)
		storage.Ordered = &body
		if body.AutoScaling != nil {
			storage.AutoScaling.State = contabo.AutoScalingTypeResponseState(body.AutoScaling.State)
			storage.AutoScaling.SizeLimitTB = body.AutoScaling.SizeLimitTB
		}
		storage.Status = contabo.ObjectStorageResponseStatusORDERPROCESSING
		end := contabo.ObjectStorageResponseStatusREADY
		if s.storage.failNext != "" {
			end, s.storage.failNext = s.storage.failNext, ""
		}
		storage.next = []objectStorageStep{
			{contabo.ObjectStorageResponseStatusPROVISIONING, body.TotalPurchasedSpaceTB}, {end, body.TotalPurchasedSpaceTB},
		}
		writeJSON(w, http.StatusCreated, wrapped(r, contabo.CreateObjectStorageResponseData{
			ObjectStorageId: storage.ObjectStorageId, DisplayName: storage.DisplayName, Region: storage.Region,
			DataCenter: storage.DataCenter, S3Url: storage.S3Url, S3TenantId: storage.S3TenantId,
			TotalPurchasedSpaceTB: storage.TotalPurchasedSpaceTB, AutoScaling: storage.AutoScaling,
			Status:      contabo.CreateObjectStorageResponseDataStatus(storage.Status),
			CreatedDate: storage.CreatedDate, CancelDate: storage.CancelDate, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	// known hands the storage named in the path to a handler, or answers 404.
	known := func(handle func(http.ResponseWriter, *http.Request, *ObjectStorage)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			storage := s.storage.byID[r.PathValue("objectStorageId")]
			if storage == nil {
				notFound(w, "Object storage", r.PathValue("objectStorageId"))
				return
			}
			handle(w, r, storage)
		}
	}

	s.mux.HandleFunc("GET /v1/object-storages/{objectStorageId}", known(func(w http.ResponseWriter, r *http.Request, storage *ObjectStorage) {
		if len(storage.next) > 0 && !s.storage.stalled {
			storage.Status, storage.TotalPurchasedSpaceTB = storage.next[0].status, storage.next[0].space
			storage.next = storage.next[1:]
		}
		writeJSON(w, http.StatusOK, wrapped(r, storage.ObjectStorageResponse))
	}))

	cancelAnswer := func(storage *ObjectStorage) contabo.CancelObjectStorageResponseData {
		return contabo.CancelObjectStorageResponseData{
			ObjectStorageId: storage.ObjectStorageId, DisplayName: storage.DisplayName, CancelDate: storage.CancelDate,
			TenantId: tenantID, CustomerId: customerID,
		}
	}

	// A rename answers with the type made for a cancellation, date included.
	s.mux.HandleFunc("PATCH /v1/object-storages/{objectStorageId}", known(func(w http.ResponseWriter, r *http.Request, storage *ObjectStorage) {
		storage.DisplayName = decode[contabo.PatchObjectStorageRequest](r).DisplayName
		writeJSON(w, http.StatusOK, wrapped(r, cancelAnswer(storage)))
	}))

	s.mux.HandleFunc("POST /v1/object-storages/{objectStorageId}/resize", known(func(w http.ResponseWriter, r *http.Request, storage *ObjectStorage) {
		body := decode[contabo.UpgradeObjectStorageRequest](r)
		space := storage.TotalPurchasedSpaceTB
		if body.TotalPurchasedSpaceTB != nil {
			if *body.TotalPurchasedSpaceTB < space {
				writeError(w, http.StatusBadRequest, "No downgrade possible")
				return
			}
			space = *body.TotalPurchasedSpaceTB
		}
		storage.Resized = &body
		if body.AutoScaling != nil {
			if body.AutoScaling.State != nil {
				storage.AutoScaling.State = contabo.AutoScalingTypeResponseState(*body.AutoScaling.State)
			}
			if body.AutoScaling.SizeLimitTB != nil {
				storage.AutoScaling.SizeLimitTB = *body.AutoScaling.SizeLimitTB
			}
		}
		// Still ready at its old size on the first look, which a caller must
		// not take for the end of the work.
		storage.next = []objectStorageStep{
			{contabo.ObjectStorageResponseStatusREADY, storage.TotalPurchasedSpaceTB},
			{contabo.ObjectStorageResponseStatusUPGRADING, storage.TotalPurchasedSpaceTB},
			{contabo.ObjectStorageResponseStatusREADY, space},
		}
		writeJSON(w, http.StatusOK, wrapped(r, contabo.UpgradeObjectStorageResponseData{
			ObjectStorageId: storage.ObjectStorageId, DisplayName: storage.DisplayName, Region: storage.Region,
			DataCenter: storage.DataCenter, S3Url: storage.S3Url, TotalPurchasedSpaceTB: storage.TotalPurchasedSpaceTB,
			AutoScaling: storage.AutoScaling, Status: contabo.UpgradeObjectStorageResponseDataStatus(storage.Status),
			CreatedDate: storage.CreatedDate.Format(time.RFC3339), TenantId: tenantID, CustomerId: customerID,
		}))
	}))

	s.mux.HandleFunc("PATCH /v1/object-storages/{objectStorageId}/cancel", known(func(w http.ResponseWriter, r *http.Request, storage *ObjectStorage) {
		if !storage.CancelDate.IsZero() {
			writeError(w, http.StatusConflict, "Object storage is already cancelled")
			return
		}
		storage.CancelDate = openapi_types.Date{Time: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}
		if date := decode[contabo.CancelObjectStorageRequest](r).CancelDate; date != nil {
			storage.CancelDate.Time = *date
		}
		storage.Cancellations++
		writeJSON(w, http.StatusOK, wrapped(r, cancelAnswer(storage)))
	}))

	s.mux.HandleFunc("GET /v1/object-storages/{objectStorageId}/stats", known(func(w http.ResponseWriter, r *http.Request, storage *ObjectStorage) {
		writeJSON(w, http.StatusOK, wrapped(r, contabo.ObjectStoragesStatsResponseData{
			UsedSpaceTB: storage.UsedSpaceTB, UsedSpacePercentage: 100 * storage.UsedSpaceTB / storage.TotalPurchasedSpaceTB,
			NumberOfObjects: storage.NumberOfObjects, TenantId: tenantID, CustomerId: customerID,
		}))
	}))

	s.mux.HandleFunc("GET /v1/users/{userId}/object-storages/credentials", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		var found []map[string]any
		for _, c := range s.storage.credentials {
			if c.userID == r.PathValue("userId") && matchesStorageFilter(query.Get("objectStorageId"), c.ObjectStorageId) &&
				matchesStorageFilter(query.Get("regionName"), c.Region) && matchesStorageFilter(query.Get("displayName"), c.DisplayName) {
				found = append(found, c.answer())
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	knownCredential := func(change func(*objectStorageCredential)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id := pathInt(r, "credentialId")
			for i := range s.storage.credentials {
				c := &s.storage.credentials[i]
				if c.id == id && c.userID == r.PathValue("userId") && c.ObjectStorageId == r.PathValue("objectStorageId") {
					change(c)
					writeJSON(w, http.StatusOK, wrapped(r, c.answer()))
					return
				}
			}
			notFound(w, "Credential", id)
		}
	}
	const credential = " /v1/users/{userId}/object-storages/{objectStorageId}/credentials/{credentialId}"
	s.mux.HandleFunc("GET"+credential, knownCredential(func(*objectStorageCredential) {}))
	s.mux.HandleFunc("PATCH"+credential, knownCredential(func(c *objectStorageCredential) { c.SecretKey = s.newStorageSecretKey() }))
}

// matchesStorageFilter is a list filter: an empty one lets everything through.
func matchesStorageFilter(filter, value string) bool { return filter == "" || filter == value }

func storageMatching[T any](items []T, keep func(T) bool) []T {
	var found []T
	for _, item := range items {
		if keep(item) {
			found = append(found, item)
		}
	}
	return found
}
