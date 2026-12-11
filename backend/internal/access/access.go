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
}

func Public() Rule         { return Rule{Public: true} }
func SignedIn() Rule       { return Rule{} }
func Can(perm string) Rule { return Rule{Perm: perm} }
func (r Rule) Again() Rule { r.Reauth = true; return r }

type Handler func(w http.ResponseWriter, r *http.Request) error

// Guard checks a rule and returns the request with the caller attached.
type Guard func(w http.ResponseWriter, r *http.Request, rule Rule) (*http.Request, error)

type Route struct {
	Method, Path string
	Rule         Rule
}

type Router struct {
	mux    chi.Router
	prefix string
	guard  Guard
	Routes []Route
}

func NewRouter(mux chi.Router, prefix string, guard Guard) *Router {
	return &Router{mux: mux, prefix: prefix, guard: guard}
}

func (rt *Router) Handle(method, path string, rule Rule, h Handler) {
	rt.Routes = append(rt.Routes, Route{method, rt.prefix + path, rule})
	rt.mux.MethodFunc(method, path, func(w http.ResponseWriter, r *http.Request) {
		r, err := rt.guard(w, r, rule)
		if err == nil {
			err = h(w, r)
		}
		if err != nil {
			httpx.Fail(w, r, err)
		}
	})
}
