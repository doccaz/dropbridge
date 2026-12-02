package server

import "net/http"

// Authorisation is deliberately one small seam. Today there is a single administrator, identified by the bearer
// token, who may do everything. Every route that changes files is registered with the permission it needs, and
// the check is made by the registration itself (see fileRoutes), so a handler cannot forget it. Accounts and
// roles are out of scope, but they would only have to implement Authorizer.

// Actor is who is asking.
type Actor struct{ ID string }

// Permission names one kind of action.
type Permission string

const (
	PermFilesBrowse  Permission = "files.browse"
	PermFilesCreate  Permission = "files.create"
	PermFilesRename  Permission = "files.rename"
	PermFilesMove    Permission = "files.move"
	PermFilesDelete  Permission = "files.delete"
	PermFilesRestore Permission = "files.restore"
	PermFilesPurge   Permission = "files.purge"
)

type Authorizer interface {
	Allow(a Actor, p Permission) bool
}

// AuthorizerFunc adapts a function to an Authorizer.
type AuthorizerFunc func(Actor, Permission) bool

func (f AuthorizerFunc) Allow(a Actor, p Permission) bool { return f(a, p) }

// actor identifies who made a request that already passed authentication: the administrator.
func (a *admin) actor(r *http.Request) Actor { return Actor{ID: "admin"} }

func (a *admin) allowed(r *http.Request, p Permission) bool {
	if a.Authorizer == nil {
		return true
	}
	return a.Authorizer.Allow(a.actor(r), p)
}

// permit wraps a handler so that it only runs when the actor holds the permission.
func (a *admin) permit(p Permission, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.allowed(r, p) {
			http.Error(w, "you are not allowed to do that", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}
