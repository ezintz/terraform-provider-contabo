package fakeapi

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

// Troubleshooting checks, check collections and remedies. "Run" stands for
// any of the three.
type troubleshootingState struct {
	checks      []*fakeCheck // each list in the order things were started
	collections []*fakeCollection
	remedies    []*fakeRemedy
	templates   []contabo.ExtCheckCollectionTemplateResponse

	nextStatus string
	stuck      bool
}

// The answers are built from types of the stand-in's own, so that an id the
// generated client holds in a type too small is not rounded here in the same
// way, which would hide the fault from the tests.
type fakeRun struct {
	Internal     bool      `json:"internal"`
	Status       string    `json:"status"`
	ObjectType   string    `json:"objectType"`
	ObjectID     string    `json:"objectId"`
	CreatedDate  time.Time `json:"createdDate"`
	ModifiedDate time.Time `json:"modifiedDate"`
	TenantID     string    `json:"tenantId"`
	CustomerID   string    `json:"customerId"`

	outcome string
}

type fakeCheck struct {
	fakeRun
	CheckID           int64                           `json:"checkId"`
	CheckCollectionID int64                           `json:"checkCollectionId"`
	CheckTemplateID   int64                           `json:"checkTemplateId"`
	Name              string                          `json:"name"`
	Note              string                          `json:"note"`
	InternalNote      string                          `json:"internalNote"`
	DurationMs        int64                           `json:"durationMs"`
	RemedyTemplates   []contabo.RemedyTemplateSummary `json:"remedyTemplates"`
}

type fakeCollection struct {
	fakeRun
	CheckCollectionID         int64               `json:"checkCollectionId"`
	CheckCollectionTemplateID int64               `json:"checkCollectionTemplateId"`
	CheckTemplates            []fakeCheckTemplate `json:"checkTemplates"`
	Checks                    []*fakeCheck        `json:"checks"`
}

type fakeCheckTemplate struct {
	CheckID         int64               `json:"checkId"`
	CheckTemplateID int64               `json:"checkTemplateId"`
	RunConcurrent   bool                `json:"runConcurrent"`
	IgnoreErrors    bool                `json:"ignoreErrors"`
	CheckTemplates  []fakeCheckTemplate `json:"checkTemplates"`
}

type fakeRemedy struct {
	fakeRun
	RemedyID           int64  `json:"remedyId"`
	RemedyCollectionID int64  `json:"remedyCollectionId"`
	RemedyTemplateID   int64  `json:"remedyTemplateId"`
	Name               string `json:"name"`
	Note               string `json:"note"`
	InternalNote       string `json:"internalNote"`
	DurationMs         int64  `json:"durationMs"`
}

const (
	statusQueued    = "queued"
	statusRunning   = "running"
	statusCancelled = "cancelled"
)

func (run *fakeRun) unfinished() bool {
	return run.Status == statusQueued || run.Status == statusRunning
}

// EndNextRunAs makes the next check, check collection or remedy that is
// started end with this status instead of "successful".
func (s *Server) EndNextRunAs(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.troubleshooting.nextStatus = status
}

// StallRuns leaves everything that is started unfinished for good, or lets it
// go on again.
func (s *Server) StallRuns(stuck bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.troubleshooting.stuck = stuck
}

// AddCheck puts a finished check of its own in place.
func (s *Server) AddCheck(objectID string, templateID int64, status string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	check := s.newCheck(objectID, templateID, 0)
	check.end(status)
	return check.CheckID
}

// AddCheckCollection puts a finished check collection in place.
func (s *Server) AddCheckCollection(objectID string, templateID int64) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	collection := s.newCollection(objectID, templateID)
	collection.end("successful")
	return collection.CheckCollectionID
}

// AddRemedy puts a finished remedy in place.
func (s *Server) AddRemedy(objectID string, templateID int64, status string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	remedy := s.newRemedy(objectID, templateID, 0)
	remedy.end(status)
	return remedy.RemedyID
}

// AddCheckCollectionTemplate puts a template in place that runs check template
// 2 first, then 3 and 4 below it, as in the example of the API description.
func (s *Server) AddCheckCollectionTemplate(name string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.newID()
	nested := []contabo.CheckCollectionTemplatesCheckTemplates{
		{CheckTemplateId: 3, RunConcurrent: true},
		{CheckTemplateId: 4, RunConcurrent: true, IgnoreErrors: true, RemedyTemplates: &restartRemedy},
	}
	s.troubleshooting.templates = append(s.troubleshooting.templates, contabo.ExtCheckCollectionTemplateResponse{
		CheckCollectionTemplateId: float64(id), Name: name, Description: "What " + name + " does",
		ObjectType:     contabo.ExtCheckCollectionTemplateResponseObjectTypeVserver,
		CheckTemplates: []contabo.CheckCollectionTemplatesCheckTemplates{{CheckTemplateId: 2, CheckTemplates: &nested}},
		CreatedDate:    now, ModifiedDate: now, TenantId: tenantID, CustomerId: customerID,
	})
	return id
}

// RemoveRun makes Contabo forget a check, check collection or remedy.
func (s *Server) RemoveRun(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := &s.troubleshooting
	t.checks = slices.DeleteFunc(t.checks, func(c *fakeCheck) bool { return c.CheckID == id })
	t.collections = slices.DeleteFunc(t.collections, func(c *fakeCollection) bool { return c.CheckCollectionID == id })
	t.remedies = slices.DeleteFunc(t.remedies, func(r *fakeRemedy) bool { return r.RemedyID == id })
}

// RemedyIDs lists the remedies there are, in the order they were started.
func (s *Server) RemedyIDs() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []int64
	for _, r := range s.troubleshooting.remedies {
		ids = append(ids, r.RemedyID)
	}
	return ids
}

// RunStatuses lists the status of every check, then every check collection,
// then every remedy there is, each in the order they were started.
func (s *Server) RunStatuses() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var statuses []string
	for _, c := range s.troubleshooting.checks {
		statuses = append(statuses, c.Status)
	}
	for _, c := range s.troubleshooting.collections {
		statuses = append(statuses, c.Status)
	}
	for _, r := range s.troubleshooting.remedies {
		statuses = append(statuses, r.Status)
	}
	return statuses
}

var restartRemedy = []contabo.RemedyTemplateSummary{{
	Id: 101, Name: "instance_restart_remedy_name", Description: "instance_restart_remedy_description",
}}

// newRunID returns odd ids above 2^24. A provider that holds ids in a type too
// small, such as a 32-bit float, rounds them to a neighbour, reads or cancels
// the wrong thing and fails its tests.
func (s *Server) newRunID() int64 { return 1<<24 + 2*s.newID() + 1 }

func (s *Server) newRun(objectID string) fakeRun {
	outcome := "successful"
	if s.troubleshooting.nextStatus != "" {
		outcome, s.troubleshooting.nextStatus = s.troubleshooting.nextStatus, ""
	}
	return fakeRun{
		Status: statusQueued, ObjectType: "vserver", ObjectID: objectID,
		CreatedDate: now, ModifiedDate: now, TenantID: tenantID, CustomerID: customerID,
		outcome: outcome,
	}
}

func (s *Server) newCheck(objectID string, templateID, collectionID int64) *fakeCheck {
	check := &fakeCheck{
		fakeRun: s.newRun(objectID), CheckID: s.newRunID(), CheckTemplateID: templateID,
		CheckCollectionID: collectionID, Name: "Ping check", RemedyTemplates: restartRemedy,
	}
	s.troubleshooting.checks = append(s.troubleshooting.checks, check)
	return check
}

func (s *Server) newCollection(objectID string, templateID int64) *fakeCollection {
	collection := &fakeCollection{
		fakeRun: s.newRun(objectID), CheckCollectionID: s.newRunID(), CheckCollectionTemplateID: templateID,
	}
	var start func(templates []contabo.CheckCollectionTemplatesCheckTemplates) []fakeCheckTemplate
	start = func(templates []contabo.CheckCollectionTemplatesCheckTemplates) []fakeCheckTemplate {
		started := []fakeCheckTemplate{}
		for _, template := range templates {
			check := s.newCheck(objectID, int64(template.CheckTemplateId), collection.CheckCollectionID)
			collection.Checks = append(collection.Checks, check)
			var nested []contabo.CheckCollectionTemplatesCheckTemplates
			if template.CheckTemplates != nil {
				nested = *template.CheckTemplates
			}
			started = append(started, fakeCheckTemplate{
				CheckID: check.CheckID, CheckTemplateID: check.CheckTemplateID,
				RunConcurrent: template.RunConcurrent, IgnoreErrors: template.IgnoreErrors,
				CheckTemplates: start(nested),
			})
		}
		return started
	}
	if template := s.findTemplate(templateID); template != nil {
		collection.CheckTemplates = start(template.CheckTemplates)
	}
	s.troubleshooting.collections = append(s.troubleshooting.collections, collection)
	return collection
}

func (s *Server) newRemedy(objectID string, templateID, collectionID int64) *fakeRemedy {
	remedy := &fakeRemedy{
		fakeRun: s.newRun(objectID), RemedyID: s.newRunID(), RemedyTemplateID: templateID, RemedyCollectionID: collectionID,
		Name: "Instance restart",
		// The description demands a note at all times and allows only the
		// results of a finished remedy. What Contabo really answers while one
		// is running is not known.
		Note: "remedy_internal_error", InternalNote: "remedy_internal_error_internal",
	}
	s.troubleshooting.remedies = append(s.troubleshooting.remedies, remedy)
	return remedy
}

func (c *fakeCheck) end(status string) {
	c.Status = status
	if status != statusCancelled {
		c.Note, c.InternalNote, c.DurationMs = "Ping ended as "+status, "internal: "+status, 4711
	}
}

func (c *fakeCollection) end(status string) {
	c.Status = status
	for i, check := range c.Checks {
		switch {
		case status == statusCancelled, i == 0:
			check.end(status)
		default:
			check.end("successful")
		}
	}
}

func (r *fakeRemedy) end(status string) {
	r.Status = status
	switch status {
	case "successful":
		r.Note, r.InternalNote, r.DurationMs = "instance_reboot_successful", "instance_reboot_successful_internal", 4711
	case "failed":
		r.Note, r.DurationMs = "fail_remedy_failed", 4711
	}
}

// look moves something unfinished one step on: the first read finds it
// queued, the second running, the third finished.
func (s *Server) look(run *fakeRun, end func(status string)) {
	switch {
	case !run.unfinished() || s.troubleshooting.stuck && run.Status == statusRunning:
	case run.Status == statusQueued:
		run.Status = statusRunning
	default:
		end(run.outcome)
	}
}

func (s *Server) findTemplate(id int64) *contabo.ExtCheckCollectionTemplateResponse {
	for i := range s.troubleshooting.templates {
		if int64(s.troubleshooting.templates[i].CheckCollectionTemplateId) == id {
			return &s.troubleshooting.templates[i]
		}
	}
	return nil
}

// without leaves out the checks whose status the caller excluded.
func (c *fakeCollection) without(statuses []string) *fakeCollection {
	left := *c
	left.CheckTemplates = append([]fakeCheckTemplate{}, c.CheckTemplates...)
	left.Checks = []*fakeCheck{}
	for _, check := range c.Checks {
		if !slices.Contains(statuses, check.Status) {
			left.Checks = append(left.Checks, check)
		}
	}
	return &left
}

// matches applies the filters all list calls have in common.
func matches(r *http.Request, created, modified time.Time, equal map[string]string) bool {
	query := r.URL.Query()
	for name, value := range equal {
		if query.Has(name) && query.Get(name) != value {
			return false
		}
	}
	within := func(at time.Time, from, to string) bool {
		if start, err := time.Parse(time.RFC3339, query.Get(from)); err == nil && at.Before(start) {
			return false
		}
		end, err := time.Parse(time.RFC3339, query.Get(to))
		return err != nil || !at.After(end)
	}
	return within(created, "creationStartTime", "creationEndTime") &&
		within(modified, "modificationStartTime", "modificationEndTime")
}

func (s *Server) troubleshootingRoutes() {
	t := &s.troubleshooting
	number := func(n int64) string { return strconv.FormatInt(n, 10) }
	const root = "/v1/troubleshooting/"

	findCheck := func(r *http.Request) *fakeCheck {
		for _, c := range t.checks {
			if c.CheckID == pathInt(r, "id") {
				return c
			}
		}
		return nil
	}
	findCollection := func(r *http.Request) *fakeCollection {
		for _, c := range t.collections {
			if c.CheckCollectionID == pathInt(r, "id") {
				return c
			}
		}
		return nil
	}
	findRemedy := func(r *http.Request) *fakeRemedy {
		for _, remedy := range t.remedies {
			if remedy.RemedyID == pathInt(r, "id") {
				return remedy
			}
		}
		return nil
	}
	refused := func(w http.ResponseWriter, run *fakeRun) bool {
		if run.unfinished() {
			return false
		}
		writeError(w, http.StatusConflict, "Already finished with status "+run.Status)
		return true
	}

	s.mux.HandleFunc("GET "+root+"checks", func(w http.ResponseWriter, r *http.Request) {
		var found []*fakeCheck
		for _, c := range t.checks {
			if matches(r, c.CreatedDate, c.ModifiedDate, map[string]string{
				"objectType": c.ObjectType, "objectId": c.ObjectID, "status": c.Status,
				"checkCollectionId": number(c.CheckCollectionID), "checkTemplateId": number(c.CheckTemplateID),
			}) {
				found = append(found, c)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})
	s.mux.HandleFunc("POST "+root+"checks", func(w http.ResponseWriter, r *http.Request) {
		body := decode[struct {
			ObjectID                           string
			CheckTemplateID, CheckCollectionID int64
		}](r)
		writeJSON(w, http.StatusCreated, wrapped(r, s.newCheck(body.ObjectID, body.CheckTemplateID, body.CheckCollectionID)))
	})
	s.mux.HandleFunc("GET "+root+"checks/{id}", func(w http.ResponseWriter, r *http.Request) {
		c := findCheck(r)
		if c == nil {
			notFound(w, "Check", r.PathValue("id"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, c))
		s.look(&c.fakeRun, c.end)
	})
	s.mux.HandleFunc("PATCH "+root+"checks/{id}", func(w http.ResponseWriter, r *http.Request) {
		c := findCheck(r)
		if c == nil {
			notFound(w, "Check", r.PathValue("id"))
			return
		}
		if refused(w, &c.fakeRun) {
			return
		}
		c.end(statusCancelled)
		writeJSON(w, http.StatusOK, wrapped(r, c))
	})

	s.mux.HandleFunc("GET "+root+"check-collections", func(w http.ResponseWriter, r *http.Request) {
		var found []*fakeCollection
		for _, c := range t.collections {
			if matches(r, c.CreatedDate, c.ModifiedDate, map[string]string{
				"objectType": c.ObjectType, "objectId": c.ObjectID,
				"checkCollectionTemplateId": number(c.CheckCollectionTemplateID),
			}) {
				found = append(found, c.without(r.URL.Query()["excludeCheckStatuses"]))
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})
	s.mux.HandleFunc("POST "+root+"check-collections", func(w http.ResponseWriter, r *http.Request) {
		body := decode[struct {
			ObjectID                  string
			CheckCollectionTemplateID int64
		}](r)
		if s.findTemplate(body.CheckCollectionTemplateID) == nil {
			notFound(w, "Check collection template", body.CheckCollectionTemplateID)
			return
		}
		writeJSON(w, http.StatusCreated, wrapped(r, s.newCollection(body.ObjectID, body.CheckCollectionTemplateID)))
	})
	s.mux.HandleFunc("GET "+root+"check-collections/{id}", func(w http.ResponseWriter, r *http.Request) {
		c := findCollection(r)
		if c == nil {
			notFound(w, "Check collection", r.PathValue("id"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, c.without(r.URL.Query()["excludeCheckStatuses"])))
		s.look(&c.fakeRun, c.end)
	})
	s.mux.HandleFunc("PATCH "+root+"check-collections/{id}", func(w http.ResponseWriter, r *http.Request) {
		c := findCollection(r)
		if c == nil {
			notFound(w, "Check collection", r.PathValue("id"))
			return
		}
		if refused(w, &c.fakeRun) {
			return
		}
		c.end(statusCancelled)
		writeJSON(w, http.StatusOK, wrapped(r, c.without(nil)))
	})

	s.mux.HandleFunc("GET "+root+"check-collection-templates", func(w http.ResponseWriter, r *http.Request) {
		var found []contabo.ExtCheckCollectionTemplateResponse
		for _, template := range t.templates {
			if matches(r, template.CreatedDate, template.ModifiedDate, map[string]string{"objectType": string(template.ObjectType)}) {
				found = append(found, template)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})
	s.mux.HandleFunc("GET "+root+"check-collection-templates/{id}", func(w http.ResponseWriter, r *http.Request) {
		template := s.findTemplate(pathInt(r, "id"))
		if template == nil {
			notFound(w, "Check collection template", r.PathValue("id"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, template))
	})

	s.mux.HandleFunc("GET "+root+"remedies", func(w http.ResponseWriter, r *http.Request) {
		var found []*fakeRemedy
		for _, remedy := range t.remedies {
			if matches(r, remedy.CreatedDate, remedy.ModifiedDate, map[string]string{
				"objectType": remedy.ObjectType, "objectId": remedy.ObjectID, "status": remedy.Status,
				"remedyCollectionId": number(remedy.RemedyCollectionID), "remedyTemplateId": number(remedy.RemedyTemplateID),
			}) {
				found = append(found, remedy)
			}
		}
		writeJSON(w, http.StatusOK, paged(s, r, found))
	})
	s.mux.HandleFunc("POST "+root+"remedies", func(w http.ResponseWriter, r *http.Request) {
		body := decode[struct {
			ObjectID                             string
			RemedyTemplateID, RemedyCollectionID int64
		}](r)
		writeJSON(w, http.StatusCreated, wrapped(r, s.newRemedy(body.ObjectID, body.RemedyTemplateID, body.RemedyCollectionID)))
	})
	s.mux.HandleFunc("GET "+root+"remedies/{id}", func(w http.ResponseWriter, r *http.Request) {
		remedy := findRemedy(r)
		if remedy == nil {
			notFound(w, "Remedy", r.PathValue("id"))
			return
		}
		writeJSON(w, http.StatusOK, wrapped(r, remedy))
		s.look(&remedy.fakeRun, remedy.end)
	})
	s.mux.HandleFunc("PATCH "+root+"remedies/{id}", func(w http.ResponseWriter, r *http.Request) {
		remedy := findRemedy(r)
		if remedy == nil {
			notFound(w, "Remedy", r.PathValue("id"))
			return
		}
		if refused(w, &remedy.fakeRun) {
			return
		}
		remedy.end(statusCancelled)
		writeJSON(w, http.StatusOK, wrapped(r, remedy))
	})
}
