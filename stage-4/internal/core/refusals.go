package core

import (
	"fmt"

	"exposure/internal/version"
	"exposure/internal/wire"
)

// refusal is the reason a request is not carried out, as the caller is told.
type refusal struct {
	status        int
	code, message string
}

func refuse(status int, code, message string) *refusal { return &refusal{status, code, message} }

func (r *refusal) response() wire.Response { return wire.Error(r.status, r.code, r.message) }

func unauthenticated() *refusal {
	return refuse(401, wire.CodeUnauthenticated, "a known bearer token is required")
}

func forbidden(who caller) *refusal {
	role := string(who)
	if _, isTeam := who.team(); isTeam {
		role = "a team"
	}
	return refuse(403, wire.CodeForbidden, role+" may not make this call")
}

func unknownDeployment(id string) *refusal {
	return refuse(404, wire.CodeNotFound, fmt.Sprintf("there is no deployment %q", clip(id)))
}

func unknownAdvisory(id string) *refusal {
	return refuse(404, wire.CodeNotFound, fmt.Sprintf("there is no advisory %q", clip(id)))
}

// clip keeps a message short when a path holds something far longer than an id.
func clip(id string) string {
	if len(id) > 64 {
		return id[:64] + "..."
	}
	return id
}

func unknownTeam(id string) *refusal {
	return refuse(404, wire.CodeNotFound, fmt.Sprintf("there is no team %q", id))
}

func keyReuse() *refusal {
	return refuse(409, "idempotency_key_reuse", "this key was used for a different request")
}

func staleTime(day, highest int64) *refusal {
	return refuse(409, "stale_time",
		fmt.Sprintf("day %d is before day %d, which was already accepted", day, highest))
}

// tooLate is stale_time for a scan, which may come some days after others.
func tooLate(day, earliest int64) *refusal {
	return refuse(409, "stale_time",
		fmt.Sprintf("day %d is before day %d, the earliest a scan can still be of", day, earliest))
}

func alreadyReleased(r *release) *refusal {
	return refuse(409, "already_released",
		fmt.Sprintf("%s %s is already released", r.pkg, r.version))
}

func alreadyYanked(r *release) *refusal {
	return refuse(409, "already_yanked", fmt.Sprintf("%s %s is already yanked", r.pkg, r.version))
}

func alreadyExists(advisory string) *refusal {
	return refuse(409, "already_exists", fmt.Sprintf("advisory %q already exists", advisory))
}

func alreadyExploited(a *advisory) *refusal {
	return refuse(409, "already_exploited",
		fmt.Sprintf("advisory %q is flagged since day %d", a.id, a.exploited.since))
}

func alreadyWithdrawn(a *advisory) *refusal {
	return refuse(409, "withdrawn",
		fmt.Sprintf("advisory %q was withdrawn on day %d", a.id, a.current().from.day))
}

func beforePublication(a *advisory, since int64) *refusal {
	return refuse(409, "before_publication",
		fmt.Sprintf("day %d is before day %d, when advisory %q was published", since, a.published, a.id))
}

func notExposed(d *deployment, advisory string) *refusal {
	return refuse(409, "not_exposed",
		fmt.Sprintf("deployment %q has no open exposure to advisory %q", d.id, advisory))
}

func unknownRelease(pkg pkgName, v version.V) *refusal {
	return refuse(409, "unknown_release", fmt.Sprintf("%s %s has not been released", pkg, v))
}

func tokenTaken() *refusal {
	return refuse(409, "token_taken", "a caller holds or has held this token")
}

func alreadyPlanned(day int64) *refusal {
	return refuse(409, "already_planned", fmt.Sprintf("day %d already has a plan", day))
}

func outOfReach(first, last int64) *refusal {
	return refuse(422, wire.CodeValidationFailed,
		fmt.Sprintf("as_of must be a day from %d to %d", first, last))
}

func unknowable(first, last int64) *refusal {
	return refuse(422, wire.CodeValidationFailed,
		fmt.Sprintf("known must be a day from %d to %d", first, last))
}

func storageFailed() *refusal {
	return refuse(503, wire.CodeUnavailable, "the change could not be stored; nothing changed")
}
