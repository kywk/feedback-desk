package repository

import (
	"regexp"
	"slices"
	"strings"
)

type EngineeringPolicy struct {
	Build  string   `json:"buildProfileId"`
	Test   string   `json:"testProfileId"`
	Agents []string `json:"agents"`
	Force  bool     `json:"forcePush"`
	Grants []struct {
		Principal   string   `json:"principalId"`
		Permissions []string `json:"permissions"`
	} `json:"grants"`
	Environments []Environment `json:"environments"`
}

type Environment struct {
	ID          string   `json:"environmentId"`
	Tier        string   `json:"tier"`
	Gate        string   `json:"gate"`
	Credential  string   `json:"credentialRefId"`
	Verifier    string   `json:"verifierId"`
	Agents      []string `json:"agents"`
	Operators   []string `json:"operators"`
	Fingerprint bool     `json:"fingerprintRequired"`
	Provider    string   `json:"provider"`
}

var engineeringID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

func ids(a []string) bool {
	return unique(a, true) && !slices.ContainsFunc(a, func(s string) bool { return !engineeringID.MatchString(s) })
}

func (p *EngineeringPolicy) valid() bool {
	if p.Force || !engineeringID.MatchString(p.Build) || !engineeringID.MatchString(p.Test) || !ids(p.Agents) || p.Grants == nil || len(p.Environments) == 0 {
		return false
	}
	principals := []string{}
	for _, g := range p.Grants {
		principals = append(principals, g.Principal)
		if !unique(g.Permissions, false) {
			return false
		}
		for _, a := range g.Permissions {
			if !slices.Contains(strings.Fields("read provision modify test commit push_branch open_request build deploy verify release_capacity reconcile cleanup"), a) {
				return false
			}
		}
	}
	envs := []string{}
	for _, e := range p.Environments {
		envs = append(envs, e.ID)
		if !engineeringID.MatchString(e.Credential) || !engineeringID.MatchString(e.Verifier) || !ids(e.Agents) || !ids(e.Operators) ||
			!slices.Contains(strings.Fields("sandbox development test sit uat production"), e.Tier) ||
			!slices.Contains(strings.Fields("automatic human_approval human_execution"), e.Gate) ||
			!slices.Contains(strings.Fields("github_actions gitlab_ci jenkins webhook api runner"), e.Provider) ||
			e.Tier == "uat" && e.Gate != "human_approval" || e.Tier == "production" && (e.Gate != "human_execution" || len(e.Agents) > 0) {
			return false
		}
	}
	return ids(principals) && ids(envs)
}

func (p *EngineeringPolicy) Allows(principal, action string) bool {
	for _, g := range p.Grants {
		if g.Principal == principal {
			return slices.Contains(g.Permissions, action)
		}
	}
	return false
}

// A scope ID resolves only through the operator's local binding.
func (c Config) AllowsPath(binding, action, file string) bool {
	if !relative(file) || strings.ContainsAny(file, "*?[") {
		return false
	}
	for _, part := range strings.Split(file, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	switch action {
	case "push_branch":
		action = "commit"
	case "open_request":
		action = "mr"
	case "build":
		action = "command"
	case "modify", "test", "commit":
	default:
		action = "read"
	}
	_, ok := (Scope{BindingID: binding}).permission(c, action, file, 4)
	return ok
}
