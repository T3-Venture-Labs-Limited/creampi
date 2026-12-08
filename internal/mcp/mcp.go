// Package mcp reads Pi's MCP server configuration (the user and project
// mcp.json files and servers that extensions register), merges it as Pi does,
// and plans edits to it. A Server never holds a header, environment or
// credential value: only whether such values exist.
package mcp

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Exposures are the values Pi accepts for exposure.
var Exposures = []string{"codemode", "deferred", "direct", "hidden"}

// Server is one MCP server as it is in effect.
type Server struct {
	Name         string
	Transport    string         // stdio or http
	Layer        settings.Layer // where the full definition lives; empty for an extension's
	Source       string         // user, project, project override, extension
	File         string
	Enabled      bool
	Exposure     string
	ToolRules    int // how many toolExposure entries
	Description  string
	Host         string // an HTTP server's host, without credentials, path or query
	Command      string // a stdio server's executable name only, no arguments
	HasHeaders   bool
	HasEnv       bool
	HasOAuth     bool
	Override     bool // a project entry changes enabled or exposure of a user server
	OverrideFile string
	Tools        int    // connected tools, filled by CountTools
	Extension    string // the registering extension's file, for extension servers
	Invalid      string
}

// Registered is a server an extension added with pi.registerMcpServer, as the
// bridge reports it. Its config is read for shape only and then dropped.
type Registered struct {
	Name          string
	Config        string // JSON
	ExtensionPath string
}

// Load merges user, project and extension servers. Project entries are read only
// for a trusted project (the Set already withholds them otherwise). Problems in
// a file are returned, not fatal.
func Load(set *settings.Set, reg []Registered) ([]Server, []string) {
	var problems []string
	byName := map[string]*Server{}
	var order []string
	read := func(l settings.Layer) {
		path, raw, err := set.MCPFile(l)
		if path == "" {
			return
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", path, err))
			return
		}
		if len(raw) == 0 {
			return
		}
		gjson.GetBytes(raw, "mcpServers").ForEach(func(k, v gjson.Result) bool {
			name := k.String()
			if !v.IsObject() {
				problems = append(problems, fmt.Sprintf("%s: server %q is not an object", path, name))
				return true
			}
			full := v.Get("command").Exists() || v.Get("url").Exists() || v.Get("type").Exists()
			if l == settings.Project && !full {
				// an override of a user-level server: enabled, exposure, toolExposure only
				if s, ok := byName[name]; ok {
					s.Override, s.OverrideFile = true, path
					if v.Get("enabled").Exists() {
						s.Enabled = v.Get("enabled").Bool()
					}
					if e := v.Get("exposure").String(); e != "" {
						s.Exposure = e
					}
					if v.Get("toolExposure").Exists() {
						s.ToolRules = len(v.Get("toolExposure").Map())
					}
					if s.Source == "user" {
						s.Source = "project override"
					}
					return true
				}
				problems = append(problems, fmt.Sprintf("%s: %q overrides a server that is not defined", path, name))
				return true
			}
			s := parse(name, v, l, path)
			if _, dup := byName[name]; !dup {
				order = append(order, name)
			}
			byName[name] = &s // a project entry replaces the user's
			return true
		})
	}
	read(settings.User)
	read(settings.Project)
	for _, r := range reg {
		if _, ok := byName[r.Name]; ok {
			continue // a server in mcp.json takes precedence
		}
		s := parse(r.Name, gjson.Parse(r.Config), "", "")
		s.Source, s.Extension = "extension", r.ExtensionPath
		byName[r.Name] = &s
		order = append(order, r.Name)
	}
	sort.Strings(order)
	seen := map[string]string{}
	out := make([]Server, 0, len(order))
	for _, n := range order {
		s := *byName[n]
		norm := strings.ReplaceAll(strings.ToLower(n), "-", "_")
		if other, dup := seen[norm]; dup {
			s.Invalid = "same server name as " + other + " (- and _ are the same)"
		}
		seen[norm] = n
		out = append(out, s)
	}
	return out, problems
}

func parse(name string, v gjson.Result, l settings.Layer, path string) Server {
	s := Server{Name: name, Layer: l, File: path, Enabled: true, Exposure: "codemode"}
	if l == settings.User {
		s.Source = "user"
	} else if l == settings.Project {
		s.Source = "project"
	}
	switch {
	case v.Get("url").Exists():
		s.Transport = "http"
		if u, err := url.Parse(v.Get("url").String()); err == nil {
			s.Host = u.Host
		}
	default:
		s.Transport = "stdio"
		if c := v.Get("command").String(); c != "" {
			s.Command = c[strings.LastIndex(c, "/")+1:]
		}
	}
	if t := v.Get("type").String(); t != "" && t != "stdio" {
		s.Transport = "http"
	}
	if v.Get("enabled").Exists() {
		s.Enabled = v.Get("enabled").Bool()
	}
	if e := v.Get("exposure").String(); e != "" {
		s.Exposure = e
	}
	s.ToolRules = len(v.Get("toolExposure").Map())
	s.Description = v.Get("description").String()
	s.HasHeaders = len(v.Get("headers").Map()) > 0
	s.HasEnv = len(v.Get("env").Map()) > 0
	s.HasOAuth = v.Get("oauth").Exists()
	return s
}

var nonWord = regexp.MustCompile(`[^A-Za-z0-9_]`)

// toolPrefix is how Pi names a server's tools: mcp__<server>__ with every other
// character of the server name replaced by an underscore.
func toolPrefix(name string) string { return "mcp__" + nonWord.ReplaceAllString(name, "_") + "__" }

// CountTools sets each server's tool count from the tool names Pi has. A tool
// belongs to the server with the longest matching prefix, because server names
// may themselves contain underscores.
func CountTools(servers []Server, tools []string) {
	for i := range servers {
		servers[i].Tools = 0
	}
	for _, t := range tools {
		best, bestLen := -1, 0
		for i, s := range servers {
			p := toolPrefix(s.Name)
			if strings.HasPrefix(t, p) && len(p) > bestLen {
				best, bestLen = i, len(p)
			}
		}
		if best >= 0 {
			servers[best].Tools++
		}
	}
}

// Find returns the server with a name.
func Find(servers []Server, name string) (Server, bool) {
	for _, s := range servers {
		if s.Name == name {
			return s, true
		}
	}
	return Server{}, false
}
