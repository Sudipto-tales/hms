// Package access makes every route say who may call it. Routes are added only through Router.Handle,
// and a test fails if one is mounted any other way.
package access

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"hms/internal/httpx"
)

type Rule struct {
	Public bool
	Perm   string // empty on a non-public route: any signed-in user
	Reauth bool   // password and code again in the last 5 minutes
	// Hospital routes: works before the admin has accepted the terms.
	BeforeTerms bool
	// Hospital routes: works after the subscription has ended (sign-in, the Renew screen).
	OpenWhenEnded bool
	// Hospital routes: the person themselves only, never the HMS team acting as them (persona).
	OwnOnly bool
	// Hospital routes: a write a read-only persona session may still make (signing out).
	ReadOnlyOK bool
}

func Public() Rule             { return Rule{Public: true} }
func SignedIn() Rule           { return Rule{} }
func Can(perm string) Rule     { return Rule{Perm: perm} }
func (r Rule) Again() Rule     { r.Reauth = true; return r }
func (r Rule) Early() Rule     { r.BeforeTerms = true; return r }
func (r Rule) WhenEnded() Rule { r.OpenWhenEnded = true; return r }
func (r Rule) Own() Rule       { r.OwnOnly = true; return r }
func (r Rule) Leaving() Rule   { r.ReadOnlyOK = true; return r }

type Handler func(w http.ResponseWriter, r *http.Request) error

// Guard checks a rule and returns the request with the caller attached.
type Guard func(w http.ResponseWriter, r *http.Request, rule Rule) (*http.Request, error)

// Gate lets a request into a module, or says why not. Call leave when the request is done.
type Gate func(r *http.Request, module string) (leave func(), err error)

type Route struct {
	Method, Path string
	Rule         Rule
	Module       string // empty: core, can't be switched off
}

type Router struct {
	mux    chi.Router
	prefix string
	guard  Guard
	gate   Gate
	module string
	parent *Router
	Routes []Route
}

func NewRouter(mux chi.Router, prefix string, guard Guard) *Router {
	return &Router{mux: mux, prefix: prefix, guard: guard}
}

// Module adds routes that open only while the hospital has the module.
func (rt *Router) Module(key string, gate Gate) *Router {
	return &Router{mux: rt.mux, prefix: rt.prefix, guard: rt.guard, gate: gate, module: key, parent: rt}
}

func (rt *Router) declare(r Route) {
	if rt.parent != nil {
		rt.parent.declare(r)
		return
	}
	rt.Routes = append(rt.Routes, r)
}

func (rt *Router) serve(w http.ResponseWriter, r *http.Request, h Handler) error {
	if rt.module != "" {
		leave, err := rt.gate(r, rt.module)
		if err != nil {
			return err
		}
		defer leave()
	}
	return h(w, r)
}

func (rt *Router) Handle(method, path string, rule Rule, h Handler) {
	rt.declare(Route{method, rt.prefix + path, rule, rt.module})
	rt.mux.MethodFunc(method, path, func(w http.ResponseWriter, r *http.Request) {
		r, err := rt.guard(w, r, rule)
		if err == nil {
			err = rt.serve(w, r, h)
		}
		if err != nil {
			httpx.Fail(w, r, err)
		}
	})
}
