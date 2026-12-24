package store

import (
	"fmt"
	"os"
	"path/filepath"

	"example.org/bubbleengine/internal/model"
)

// A local bearer profile. No secret is persisted in the asset catalog,
// command history, snapshot or verification environment.
type identity struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

type Review struct {
	Batch       bool   `json:"batch,omitempty"`
	Withdraw    string `json:"withdraw,omitempty"`
	Revision    string `json:"revision"`
	Target      string `json:"target"`
	Environment string `json:"environment"`
	Report      string `json:"report"`
	Publish     bool   `json:"publish,omitempty"`
}

// Outside resolves existing parent links before checking a new destination.
func Outside(project, file string) (string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	real := filepath.Join(parent, filepath.Base(abs))
	rel, err := filepath.Rel(base, real)
	if err == nil && filepath.IsLocal(rel) {
		return "", fmt.Errorf("choose a path outside the project")
	}
	if !model.SafeName(filepath.Base(real)) {
		return "", fmt.Errorf("unsafe destination name")
	}
	return real, nil
}

func (r *Repo) Issue(name, file string) (string, error) {
	if !model.ValidID(name) {
		return "", fmt.Errorf("invalid identity name %q", name)
	}
	file, err := Outside(r.Dir, file)
	if err != nil {
		return "", err
	}
	token, err := operationID()
	if err != nil {
		return "", err
	}
	data := model.Encode(identity{name, token})
	handle, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	if _, err = handle.Write(data); err == nil {
		err = handle.Sync()
	}
	if e := handle.Close(); err == nil {
		err = e
	}
	if err != nil {
		return "", err
	}
	return model.Digest(data), nil
}

func (r *Repo) Identify(file string) error {
	if r.State.Team == nil {
		return nil
	}
	if file == "" {
		return fmt.Errorf("managed project requires BE_IDENTITY profile path")
	}
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("identity file not available")
	}
	data, err := os.ReadFile(file)
	var user identity
	if err != nil || model.Decode(data, &user) != nil || user.Token == "" {
		return fmt.Errorf("invalid identity file")
	}
	grant, err := r.State.Team.Authenticate(user.Name, model.Digest(data))
	if err != nil {
		return err
	}
	r.Actor = user.Name
	r.identity = file
	r.Authority = model.Digest(model.Encode([]string{r.Actor, grant.Task, grant.Scope, grant.Revision}))
	return nil
}

func (r *Repo) recheckIdentity() error {
	if r.State.Team == nil {
		return nil
	}
	who := r.State.Team.Members[r.Actor]
	data, err := os.ReadFile(r.identity)
	if err != nil || model.Digest(data) != who.Digest {
		return fmt.Errorf("identity changed during verification")
	}
	return nil
}

// All managed writes, including commands added in the future, must enter
// one of these explicitly authorized transitions.
func (r *Repo) authorize(e Event) error {
	team := r.State.Team
	if team == nil {
		return nil
	}
	if e.By != "" && e.By != r.Actor {
		return fmt.Errorf("actor mismatch")
	}
	switch e.Action {
	case "manage", "grant", "narrow", "revoke":
		if r.Actor != team.Owner || e.Root != r.State.Root {
			return fmt.Errorf("owner required")
		}
	case "draft", "stage":
		if e.Assignment == nil || e.Assignment.Actor != r.Actor || e.Root != r.State.Root {
			return fmt.Errorf("invalid draft assignment")
		}
		return team.Current(*e.Assignment)
	case "review", "apply":
		if e.Assignment == nil || e.Item == "" || e.Details == nil {
			return fmt.Errorf("missing review record")
		}
		if err := team.Admit(*e.Assignment, r.Actor); err != nil {
			return err
		}
		if e.Action == "review" {
			if e.Root != r.State.Root || len(e.Selections) != 0 {
				return fmt.Errorf("review cannot select")
			}
			if !e.Details.Publish && e.Ref != r.State.Root {
				return fmt.Errorf("review cannot publish without explicit request")
			}
			if e.Details.Revision != team.Members[r.Actor].Revision {
				return fmt.Errorf("stale review authority")
			}
			stage, err := r.State.FindEvent("stage", e.Item)
			if err != nil || stage.Assignment == nil || *stage.Assignment != *e.Assignment {
				return fmt.Errorf("stage assignment changed")
			}
			if e.Details.Batch {
				return r.checkBatch(e)
			}
			if e.Details.Publish {
				var submitted Submission
				if err := r.Note(e.Item, &submitted); err != nil {
					return err
				}
				version := model.Reference(submitted.Asset)
				trial, err := r.DB.Select(r.State.Root, e.Assignment.Slot, version)
				if err != nil || trial != e.Ref || trial != e.Details.Target {
					return fmt.Errorf("publication must match the reviewed position and staged bytes")
				}
			}
			return nil
		}
		review, err := r.State.Approved(e.Item, r.Actor)
		if err != nil {
			return err
		}
		if e.Approval != review.Op || *e.Details != *review.Details || review.Assignment == nil || *e.Assignment != *review.Assignment || e.Details.Target != e.Root {
			return fmt.Errorf("request does not match the recorded independent review")
		}
		if e.Details.Batch {
			return r.checkBatch(e)
		}
		if len(e.Selections) != 1 || e.Selections[e.Assignment.Slot] != e.Ref {
			return fmt.Errorf("apply scope mismatch")
		}
		approved, err := r.DB.Select(r.State.Root, e.Assignment.Slot, e.Ref)
		if err != nil || approved != e.Root {
			return fmt.Errorf("apply must only update the reviewed position")
		}
	default:
		return fmt.Errorf("managed project requires a staged independent review")
	}
	return nil
}
