package fakeapi

import (
	"cmp"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// imageReadsUntilDone is how many reads of a new image find it still
// downloading.
const imageReadsUntilDone = 3

const (
	imageSizeMB        = 1024
	imageStorageSizeMB = 25600
)

// Custom images and snapshots.
type imageState struct {
	images      []*fakeImage // in the order they were made
	nextFailure string
	stuck       bool
	snapshots   []contabo.SnapshotResponse // in the order they were taken
	rollbacks   []Rollback
}

type fakeImage struct {
	contabo.ListImageResponseData
	readsLeft int
	failure   string
}

// Rollback is one call that put a server back to a snapshot.
type Rollback struct {
	InstanceID int64
	SnapshotID string
}

// AddImage puts a finished image in place: one of Contabo's own when standard
// is true, a custom one otherwise.
func (s *Server) AddImage(name, osType string, standard bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	image := s.newImage(name, osType)
	image.StandardImage = standard
	image.Status = "downloaded"
	image.SizeMb, image.UploadedSizeMb = imageSizeMB, imageSizeMB
	return image.ImageId
}

// TagImage puts a tag on an image.
func (s *Server) TagImage(id string, tagID int64, tagName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if image := s.findImage(id); image != nil {
		image.Tags = append(image.Tags, contabo.AssignedTagResponse{TagId: float32(tagID), TagName: tagName})
	}
}

// RemoveImage deletes an image behind the provider's back.
func (s *Server) RemoveImage(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteImage(id)
}

// FailNextImage makes the download of the next image that is created end in
// an error with this message.
func (s *Server) FailNextImage(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.images.nextFailure = message
}

// StallImages makes every download stay unfinished for good, or go on again.
func (s *Server) StallImages(stuck bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.images.stuck = stuck
}

// ImageIDs lists the images there are, in the order they were made.
func (s *Server) ImageIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for _, image := range s.images.images {
		ids = append(ids, image.ImageId)
	}
	return ids
}

// AddSnapshot puts a snapshot in place as if it had been taken in the
// customer panel.
func (s *Server) AddSnapshot(instanceID int64, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newSnapshot(instanceID, name, undescribed).SnapshotId
}

// RemoveSnapshot deletes a snapshot behind the provider's back, as Contabo
// does by itself on its auto-delete date.
func (s *Server) RemoveSnapshot(instanceID int64, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.findSnapshot(instanceID, id); i >= 0 {
		s.images.snapshots = slices.Delete(s.images.snapshots, i, i+1)
	}
}

// Rollbacks lists the rollbacks that were asked for, oldest first.
func (s *Server) Rollbacks() []Rollback {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.images.rollbacks)
}

func (s *Server) newImage(name, osType string) *fakeImage {
	image := &fakeImage{ListImageResponseData: contabo.ListImageResponseData{
		ImageId:          fmt.Sprintf("9b1deb4d-3b7d-4bad-9bdd-%012d", s.newID()),
		TenantId:         tenantID,
		CustomerId:       customerID,
		Name:             name,
		OsType:           osType,
		Format:           "qcow2",
		CreationDate:     now,
		LastModifiedDate: now,
		Tags:             []contabo.AssignedTagResponse{},
	}}
	s.images.images = append(s.images.images, image)
	return image
}

func (s *Server) findImage(id string) *fakeImage {
	for _, image := range s.images.images {
		if image.ImageId == id {
			return image
		}
	}
	return nil
}

func (s *Server) deleteImage(id string) {
	s.images.images = slices.DeleteFunc(s.images.images, func(image *fakeImage) bool { return image.ImageId == id })
}

// undescribed stands for the description of a snapshot that was made without
// one. Contabo's API description contradicts itself here: the field may be left
// out of the request, but every answer must hold at least one character of it.
// What Contabo really answers is not known.
const undescribed = "No description"

func (s *Server) newSnapshot(instanceID int64, name, description string) contabo.SnapshotResponse {
	snapshot := contabo.SnapshotResponse{
		TenantId:       tenantID,
		CustomerId:     customerID,
		SnapshotId:     "snap" + strconv.FormatInt(s.newID(), 10),
		Name:           name,
		Description:    description,
		InstanceId:     instanceID,
		CreatedDate:    now,
		AutoDeleteDate: now.AddDate(0, 0, 30),
		ImageId:        "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
		ImageName:      "ubuntu-24.04",
	}
	s.images.snapshots = append(s.images.snapshots, snapshot)
	return snapshot
}

// findSnapshot returns the place of a snapshot in the list, or -1.
func (s *Server) findSnapshot(instanceID int64, id string) int {
	return slices.IndexFunc(s.images.snapshots, func(snapshot contabo.SnapshotResponse) bool {
		return snapshot.InstanceId == instanceID && snapshot.SnapshotId == id
	})
}

func (s *Server) imageRoutes() {
	s.mux.HandleFunc("GET /v1/compute/images", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		contains := func(text, part string) bool { return strings.Contains(strings.ToLower(text), strings.ToLower(part)) }
		agrees := func(filter string, value bool) bool { return filter == "" || filter == strconv.FormatBool(value) }
		found := []contabo.ListImageResponseData{}
		for _, image := range s.images.images {
			if contains(image.Name, query.Get("name")) &&
				(contains(image.Name, query.Get("search")) || contains(image.OsType, query.Get("search"))) &&
				agrees(query.Get("standardImage"), image.StandardImage) && agrees(query.Get("gpu"), image.Gpu) {
				found = append(found, image.ListImageResponseData)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/compute/images", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateCustomImageRequest](r)
		file, _, _ := strings.Cut(body.Url, "?")
		format := strings.TrimPrefix(path.Ext(file), ".")
		if format != "qcow2" && format != "iso" {
			writeError(w, http.StatusUnsupportedMediaType, "Unsupported Media Type: Please provide a direct link to an .iso or .qcow2 image.")
			return
		}
		image := s.newImage(body.Name, string(body.OsType))
		image.Url, image.Version = body.Url, body.Version
		image.Format = contabo.ListImageResponseDataFormat(format)
		if body.Description != nil {
			image.Description = *body.Description
		}
		image.Status = "downloading"
		image.readsLeft = imageReadsUntilDone
		image.failure, s.images.nextFailure = s.images.nextFailure, ""
		writeJSON(w, http.StatusCreated, wrapped(r, contabo.CreateCustomImageResponseData{
			ImageId: image.ImageId, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	// A literal path beats a wildcard, so this is not taken for an image called
	// "stats".
	s.mux.HandleFunc("GET /v1/compute/images/stats", func(w http.ResponseWriter, r *http.Request) {
		stats := contabo.CustomImagesStatsResponseData{TenantId: tenantID, CustomerId: customerID, TotalSizeMb: imageStorageSizeMB}
		for _, image := range s.images.images {
			if !image.StandardImage {
				stats.CurrentImagesCount++
				stats.UsedSizeMb += image.SizeMb
			}
		}
		stats.FreeSizeMb = stats.TotalSizeMb - stats.UsedSizeMb
		writeJSON(w, http.StatusOK, wrapped(r, stats))
	})

	s.mux.HandleFunc("GET /v1/compute/images/{imageId}", func(w http.ResponseWriter, r *http.Request) {
		image := s.findImage(r.PathValue("imageId"))
		if image == nil {
			notFound(w, "Image", r.PathValue("imageId"))
			return
		}
		if image.Status == "downloading" && !s.images.stuck {
			switch {
			case image.readsLeft > 0:
				image.readsLeft--
			case image.failure != "":
				image.Status, image.ErrorMessage = "error", image.failure
			default:
				image.Status = "downloaded"
				image.SizeMb, image.UploadedSizeMb = imageSizeMB, imageSizeMB
			}
		}
		// Contabo names the tags in the list only.
		writeJSON(w, http.StatusOK, wrapped(r, contabo.ImageResponse{
			ImageId: image.ImageId, TenantId: tenantID, CustomerId: customerID,
			Name: image.Name, Description: image.Description, Url: image.Url,
			SizeMb: image.SizeMb, UploadedSizeMb: image.UploadedSizeMb,
			OsType: image.OsType, Version: image.Version, Format: contabo.ImageResponseFormat(image.Format),
			Status: image.Status, ErrorMessage: image.ErrorMessage,
			StandardImage: image.StandardImage, Gpu: image.Gpu,
			CreationDate: image.CreationDate, LastModifiedDate: image.LastModifiedDate,
		}))
	})

	s.mux.HandleFunc("PATCH /v1/compute/images/{imageId}", func(w http.ResponseWriter, r *http.Request) {
		image := s.findImage(r.PathValue("imageId"))
		if image == nil {
			notFound(w, "Image", r.PathValue("imageId"))
			return
		}
		body := decode[contabo.UpdateCustomImageRequest](r)
		image.Name = *cmp.Or(body.Name, &image.Name)
		image.Description = *cmp.Or(body.Description, &image.Description)
		writeJSON(w, http.StatusOK, wrapped(r, contabo.UpdateCustomImageResponseData{
			ImageId: image.ImageId, TenantId: tenantID, CustomerId: customerID,
		}))
	})

	s.mux.HandleFunc("DELETE /v1/compute/images/{imageId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("imageId")
		if s.findImage(id) == nil {
			notFound(w, "Image", id)
			return
		}
		s.deleteImage(id)
		w.WriteHeader(http.StatusNoContent)
	})

	s.mux.HandleFunc("GET /v1/compute/instances/{instanceId}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		found := []contabo.SnapshotResponse{}
		for _, snapshot := range s.images.snapshots {
			if snapshot.InstanceId == pathInt(r, "instanceId") && strings.Contains(snapshot.Name, r.URL.Query().Get("name")) {
				found = append(found, snapshot)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})

	s.mux.HandleFunc("POST /v1/compute/instances/{instanceId}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		body := decode[contabo.CreateSnapshotRequest](r)
		description := undescribed
		if body.Description != nil {
			description = *body.Description
		}
		writeJSON(w, http.StatusCreated, wrapped(r, s.newSnapshot(pathInt(r, "instanceId"), body.Name, description)))
	})

	// snapshotHandler looks up the snapshot a path names and answers 404 when
	// there is none.
	snapshotHandler := func(handle func(w http.ResponseWriter, r *http.Request, place int)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			place := s.findSnapshot(pathInt(r, "instanceId"), r.PathValue("snapshotId"))
			if place < 0 {
				notFound(w, "Snapshot", r.PathValue("snapshotId"))
				return
			}
			handle(w, r, place)
		}
	}

	s.mux.HandleFunc("GET /v1/compute/instances/{instanceId}/snapshots/{snapshotId}", snapshotHandler(func(w http.ResponseWriter, r *http.Request, place int) {
		writeJSON(w, http.StatusOK, wrapped(r, s.images.snapshots[place]))
	}))

	s.mux.HandleFunc("PATCH /v1/compute/instances/{instanceId}/snapshots/{snapshotId}", snapshotHandler(func(w http.ResponseWriter, r *http.Request, place int) {
		body := decode[contabo.UpdateSnapshotRequest](r)
		snapshot := &s.images.snapshots[place]
		snapshot.Name = *cmp.Or(body.Name, &snapshot.Name)
		snapshot.Description = *cmp.Or(body.Description, &snapshot.Description)
		writeJSON(w, http.StatusOK, wrapped(r, *snapshot))
	}))

	s.mux.HandleFunc("DELETE /v1/compute/instances/{instanceId}/snapshots/{snapshotId}", snapshotHandler(func(w http.ResponseWriter, _ *http.Request, place int) {
		s.images.snapshots = slices.Delete(s.images.snapshots, place, place+1)
		w.WriteHeader(http.StatusNoContent)
	}))

	s.mux.HandleFunc("POST /v1/compute/instances/{instanceId}/snapshots/{snapshotId}/rollback", snapshotHandler(func(w http.ResponseWriter, r *http.Request, place int) {
		instanceID := pathInt(r, "instanceId")
		s.images.rollbacks = append(s.images.rollbacks, Rollback{InstanceID: instanceID, SnapshotID: r.PathValue("snapshotId")})
		// Contabo deletes the snapshots that are newer than the chosen one.
		kept := slices.Clone(s.images.snapshots[:place+1])
		for _, newer := range s.images.snapshots[place+1:] {
			if newer.InstanceId != instanceID {
				kept = append(kept, newer)
			}
		}
		s.images.snapshots = kept
		writeJSON(w, http.StatusOK, wrapped(r))
	}))
}
