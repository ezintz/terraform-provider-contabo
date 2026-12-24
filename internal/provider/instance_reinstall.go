package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/ezintz/terraform-provider-contabo/internal/contabo"
)

const (
	// lostReinstallsKey is where the private state keeps the reinstallations
	// whose answer was lost, oldest first. Private state is saved also when an
	// update fails, and is not part of the schema.
	lostReinstallsKey = "lost_reinstalls"

	// installAgainEnv names reinstallations, by request id and separated by
	// commas, that the user has found not to have happened.
	installAgainEnv = "CONTABO_INSTALL_AGAIN"
)

// oldImageCounts is how long after a lost call the old image has to be reported
// before that means the call was not carried out. When it was watched at
// Contabo, the new image showed at once and
// the installation was over in about half a minute. Contabo does not say how long an
// accepted installation can wait for its turn, and believing the old image too early
// would erase a disk, so it is 15 minutes.
var oldImageCounts = 15 * time.Minute

// lostReinstall is a call that Contabo may or may not have carried out.
type lostReinstall struct {
	RequestID   string    `json:"request_id"`
	SentAt      time.Time `json:"sent_at"`
	ImageBefore string    `json:"image_before"`
	Image       string    `json:"image"`
	// Values holds the installation arguments as text, "" for one that asks for
	// nothing, and of user_data, which can contain secrets, a digest.
	Values map[string]string `json:"values"`
	Done   bool              `json:"done,omitempty"`
}

// valuesOf gives the arguments the form they have in Values. The digest is salted
// with the request id, so that equal user data of two servers cannot be recognised
// in the state file.
func (l lostReinstall) valuesOf(m instanceResourceModel) map[string]string {
	var keys []string
	for _, key := range m.SSHKeys.Elements() {
		keys = append(keys, key.String())
	}
	slices.Sort(keys)
	password, userData := "", m.UserData.ValueString()
	if !m.RootPassword.IsNull() {
		password = strconv.FormatInt(m.RootPassword.ValueInt64(), 10)
	}
	if userData != "" {
		sum := sha256.Sum256([]byte(l.RequestID + "\n" + userData))
		userData = hex.EncodeToString(sum[:])
	}
	return map[string]string{
		"image_id": m.ImageID.ValueString(), "application_id": m.ApplicationID.ValueString(), "default_user": m.DefaultUser.ValueString(),
		"ssh_keys": strings.Join(keys, ","), "root_password": password, "user_data": userData,
	}
}

func (m *instanceResourceModel) installationArguments() map[string]attr.Value {
	return map[string]attr.Value{
		"image_id": m.ImageID, "application_id": m.ApplicationID, "default_user": m.DefaultUser,
		"ssh_keys": m.SSHKeys, "root_password": m.RootPassword, "user_data": m.UserData,
	}
}

// installed records that the server was installed as planned.
func (m *instanceResourceModel) installed(plan instanceResourceModel) {
	m.ImageID, m.ApplicationID, m.DefaultUser = plan.ImageID, known(plan.ApplicationID, m.ApplicationID), known(plan.DefaultUser, m.DefaultUser)
	m.SSHKeys = known(plan.SSHKeys, m.SSHKeys)
	m.RootPassword, m.UserData = plan.RootPassword, plan.UserData
}

// satisfies reports whether a server installed by the lost call would have what
// the configuration asks for. If not, it has to be installed again whatever became
// of that call. It takes the configuration and not the plan, because the plan
// fills arguments that were left out with what Contabo reports, which the lost
// call may have changed. As everywhere, leaving an argument out asks for nothing.
func (l lostReinstall) satisfies(config instanceResourceModel) bool {
	values := l.valuesOf(config)
	for name, argument := range config.installationArguments() {
		if !argument.IsNull() && values[name] != l.Values[name] {
			return false
		}
	}
	return true
}

// shownBy reports whether the state has everything the lost call was to set.
func (l lostReinstall) shownBy(state instanceResourceModel) bool {
	for name, value := range l.valuesOf(state) {
		if l.Values[name] != "" && value != l.Values[name] {
			return false
		}
	}
	return true
}

type privateReader interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type privateWriter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func lostReinstalls(ctx context.Context, private privateReader, diags *diag.Diagnostics) []lostReinstall {
	raw, d := private.GetKey(ctx, lostReinstallsKey)
	diags.Append(d...)
	var lost []lostReinstall
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &lost); err != nil {
			diags.AddError("The record of an earlier installation cannot be read", err.Error())
		}
	}
	return lost
}

func keepLostReinstalls(ctx context.Context, private privateWriter, lost []lostReinstall, diags *diag.Diagnostics) {
	var raw []byte // nothing removes the key
	if len(lost) > 0 {
		var err error
		if raw, err = json.Marshal(lost); err != nil {
			diags.AddError("The record of an earlier installation cannot be saved", err.Error())
			return
		}
	}
	diags.Append(private.SetKey(ctx, lostReinstallsKey, raw)...)
}

type verdict int

const (
	cannotTell verdict = iota
	carriedOut
	notCarriedOut
)

// lookUp asks Contabo what became of a lost call. The reason goes with cannotTell.
//
// What it goes by was seen at Contabo. The new image shows as soon
// as the installation begins. The log of instances has an entry under the request id
// of the call at the moment of the call, also when the image stays the same; that the
// id is the one the client sent was shown with a tag, whose log has the same fields.
// The log of instance actions holds only starts, stops and restarts. Contabo promises
// none of this, so a missing entry alone does not count as proof.
func (r *instanceResource) lookUp(ctx context.Context, id int64, l lostReinstall) (verdict, contabo.InstanceResponse, string) {
	server, err := readInstance(ctx, r.client, id)
	if err != nil {
		return cannotTell, server, "The server could not be read: " + err.Error()
	}
	image := ""
	if server.ImageId != nil {
		image = *server.ImageId
	}
	changesImage := l.ImageBefore != "" && l.Image != l.ImageBefore
	if changesImage && image == l.Image {
		return carriedOut, server, ""
	}
	entries, err := r.instanceLog(ctx, id, &l.RequestID)
	if err != nil {
		return cannotTell, server, "Contabo's audit log could not be read: " + err.Error()
	}
	if len(entries) > 0 {
		return carriedOut, server, ""
	}
	if !changesImage {
		return cannotTell, server, "Contabo's audit log has no entry for it. That speaks against an installation but does not rule it out, and the change is not one that shows on the server itself."
	}
	if image != l.ImageBefore || (!isRunning(server.Status) && !isStopped(server.Status)) {
		return cannotTell, server, fmt.Sprintf("Contabo reports the image %q and the status %q, which is neither the state before nor the one after.", image, server.Status)
	}
	if after := l.SentAt.Add(oldImageCounts); time.Now().Before(after) {
		return cannotTell, server, fmt.Sprintf("Contabo still reports the old image, but the installation may be waiting for its turn. "+
			"If that is still so after %s, OpenTofu takes it as not carried out: then plan again.", after.UTC().Format(time.RFC3339))
	}
	return notCarriedOut, server, ""
}

// instanceLog reads the audit log of one server, whole or for one request id.
func (r *instanceResource) instanceLog(ctx context.Context, id int64, requestID *string) ([]contabo.InstancesAuditResponse, error) {
	entries, err := contabo.All(func(page, size *int64) ([]contabo.InstancesAuditResponse, contabo.PaginationMeta, error) {
		reply, err := r.client.RetrieveInstancesAuditsListWithResponse(ctx, &contabo.RetrieveInstancesAuditsListParams{
			Page: page, Size: size, InstanceId: &id, RequestId: requestID,
		})
		if err != nil {
			return nil, contabo.PaginationMeta{}, err
		}
		if reply.JSON200 == nil {
			return nil, contabo.PaginationMeta{}, errNoData
		}
		return reply.JSON200.Data, reply.JSON200.UnderscorePagination, nil
	})
	// Compared here as well, in case Contabo ignores a filter.
	return slices.DeleteFunc(entries, func(e contabo.InstancesAuditResponse) bool {
		return e.InstanceId != id || (requestID != nil && !strings.EqualFold(e.RequestId, *requestID))
	}), err
}

// clockDifference is how far the clock of this machine may be ahead of Contabo's.
// Too much of it can only make the provider refuse an installation it could send.
const clockDifference = time.Minute

// installedByOthers describes an installation that began after the lost call under
// another request id. It is no proof of the call, because somebody else can have
// started it, but another one now could erase what was put on the server since.
func (r *instanceResource) installedByOthers(ctx context.Context, id int64, l lostReinstall) (string, error) {
	entries, err := r.instanceLog(ctx, id, nil)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.Changes == nil || e.Timestamp.Before(l.SentAt.Add(-clockDifference)) {
			continue
		}
		// The first of the statuses an installation passes through in the log. The
		// server itself never reports it.
		if after, _ := (*e.Changes)["new"].(map[string]any); after["status"] == "reinstalling" {
			return fmt.Sprintf("Contabo's audit log shows that an installation of this server began on %s under another request id (%s).",
				e.Timestamp.UTC().Format(time.RFC3339), e.RequestId), nil
		}
	}
	return "", nil
}

// decide says what to do about a change that needs an installation: carriedOut
// means it has happened and is only to be recorded, notCarriedOut that the server
// is to be installed. It returns the lost calls that are still of interest.
func (r *instanceResource) decide(ctx context.Context, id int64, lost []lostReinstall, config instanceResourceModel, diags *diag.Diagnostics) (verdict, []lostReinstall) {
	for len(lost) > 0 {
		last := len(lost) - 1
		match := last
		for match >= 0 && !lost[match].satisfies(config) {
			match--
		}
		if match < 0 {
			return notCarriedOut, lost
		}
		l := lost[match]
		again := strings.Split(os.Getenv(installAgainEnv), ",")
		if slices.ContainsFunc(again, func(name string) bool { return strings.EqualFold(strings.TrimSpace(name), l.RequestID) }) {
			return notCarriedOut, nil
		}
		if l.Done && match == last {
			return carriedOut, lost
		}
		found, why := cannotTell, "A later installation with other values was lost too, so either can be the one the server has now."
		if match == last {
			found, _, why = r.lookUp(ctx, id, l)
			if found != carriedOut {
				if other, err := r.installedByOthers(ctx, id, l); err != nil {
					found, why = cannotTell, "Contabo's audit log could not be read: "+err.Error()
				} else if other != "" {
					found, why = cannotTell, other
				}
			}
		}
		switch found {
		case carriedOut:
			lost[match].Done = true
			return carriedOut, lost
		case notCarriedOut:
			lost = lost[:last]
			continue
		}
		diags.AddError(fmt.Sprintf("It is not known whether server %d was installed again", id),
			fmt.Sprintf("On %s an earlier apply asked Contabo to install server %d again with the same values, and the answer was lost (request id %s). "+
				"%s\n\nInstalling once more would erase what is on the disk by now, so OpenTofu does not do it. "+
				"Find out whether the server was installed at that time, on the server or in the customer panel. Then:\n\n"+
				"- If it was, run `tofu state rm` with its address and `tofu import` with its address and %d. The next apply records the values "+
				"of the configuration without installing. Check that its plan announces no installation.\n"+
				"- If it was not, set the environment variable %s=%s for the next plan and apply. That installs the server and erases its disk.",
				l.SentAt.UTC().Format(time.RFC3339), id, l.RequestID, why, id, installAgainEnv, l.RequestID))
		return cannotTell, lost
	}
	return notCarriedOut, nil
}

// reinstall installs a server again. It returns the call when its answer was lost
// and nothing shows that Contabo carried it out. accepted can be true together
// with an error of the waiting that follows.
func (r *instanceResource) reinstall(ctx context.Context, limit time.Duration, state, plan instanceResourceModel) (accepted bool, lost *lostReinstall, err error) {
	id := state.ID.ValueInt64()
	before, err := readInstance(ctx, r.client, id)
	if err != nil {
		return false, nil, err
	}
	var diags diag.Diagnostics
	body := contabo.ReinstallInstanceRequest{
		ImageId:       plan.ImageID.ValueString(),
		SshKeys:       setOfIDs(ctx, plan.SSHKeys, &diags),
		RootPassword:  plan.RootPassword.ValueInt64Pointer(),
		UserData:      given(plan.UserData),
		DefaultUser:   (*contabo.ReinstallInstanceRequestDefaultUser)(given(plan.DefaultUser)),
		ApplicationId: given(plan.ApplicationID),
	}
	if diags.HasError() {
		return false, nil, errors.New(diags.Errors()[0].Detail())
	}

	call := lostReinstall{RequestID: uuid.NewString(), SentAt: time.Now(), Image: body.ImageId}
	if before.ImageId != nil {
		call.ImageBefore = *before.ImageId
	}
	state.installed(plan)
	call.Values = call.valuesOf(state)
	begun := r.watchForInstalling(ctx, id, before.Status)
	defer begun()

	reply, err := r.client.ReinstallInstanceWithResponse(ctx, id, &contabo.ReinstallInstanceParams{XRequestId: call.RequestID}, body)
	if err == nil && astray(reply, reply.JSON200 != nil) {
		err = unexpectedAnswer(reply)
	}
	if err != nil {
		if !mayHaveActed(err) {
			return false, nil, err
		}
		if !begun() && !r.seenAtWork(ctx, limit, id, call, before.Status) {
			return false, &call, fmt.Errorf("%w\n\nThe installation may have started all the same, and Contabo does not show it so far. "+
				"OpenTofu has noted this and will not install server %d again for the same change unless it finds that the first "+
				"installation did not happen. Plan again to have it look; if it still cannot tell, it says what to do", err, id)
		}
	}
	return true, nil, r.waitForReinstall(ctx, limit, id, before.Status)
}

// watchForInstalling looks at the server while the call that installs it is under
// way. A gateway can take a minute to give up on an answer, and an installation was
// once seen to be over after half a minute. The function returned ends the watch and
// reports whether the server was seen installing.
func (r *instanceResource) watchForInstalling(ctx context.Context, id int64, before contabo.InstanceStatus) func() bool {
	ctx, cancel := context.WithCancel(ctx)
	seen, done := false, make(chan struct{})
	go func() {
		defer close(done)
		for !seen {
			// Most answers come sooner than this and need no look at all.
			select {
			case <-ctx.Done():
				return
			case <-time.After(pollEvery):
			}
			server, err := readInstance(ctx, r.client, id)
			seen = err == nil && installingSince(before, server.Status)
		}
	}()
	return func() bool {
		cancel()
		<-done
		return seen
	}
}

// installingSince reports whether an installation has begun since the status was
// before.
func installingSince(before, now contabo.InstanceStatus) bool {
	return now == contabo.InstanceStatusInstalling && before != contabo.InstanceStatusInstalling
}

// seenAtWork looks out for the installation right after its answer was lost.
// Only then does "installing" point to that call; seen later, it could be an
// installation somebody started in the customer panel. When the image stays the
// same, that status and the audit log are the only signs there are. A look that
// fails is no reason to stop, because what lost the answer can spoil it too.
func (r *instanceResource) seenAtWork(ctx context.Context, limit time.Duration, id int64, call lostReinstall, before contabo.InstanceStatus) bool {
	looks, seen := 0, false
	err := waitFor(ctx, limit, "the search for server "+strconv.FormatInt(id, 10), func(ctx context.Context) (bool, error) {
		found, server, _ := r.lookUp(ctx, id, call)
		looks++
		seen = found == carriedOut || installingSince(before, server.Status)
		return seen || looks >= looksForReinstall, nil
	})
	return err == nil && seen
}

// waitForLostReinstall waits for an installation that an earlier apply started,
// in case it is still running, and puts the resulting power state into state.
func (r *instanceResource) waitForLostReinstall(ctx context.Context, limit time.Duration, id int64, state *instanceResourceModel) error {
	server, err := readInstance(ctx, r.client, id)
	if err == nil && server.Status == contabo.InstanceStatusInstalling {
		server, err = r.waitUntil(ctx, limit, id, fmt.Sprintf("the new installation of server %d", id), false, isRunning)
	}
	if err == nil {
		state.PowerState = powerOf(string(server.Status), state.PowerState)
	}
	return err
}
