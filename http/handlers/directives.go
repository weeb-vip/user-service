package handlers

import (
	"context"
	"fmt"

	"github.com/99designs/gqlgen/graphql"

	"github.com/weeb-vip/user-service/http/handlers/requestinfo"
	"github.com/weeb-vip/user-service/internal/xerrors"
)

// hasRoleDirective implements @hasRole(role: String!). The roles come from
// the x-user-roles header, which gateway-proxy sets only from a verified
// token. No user is UNAUTHORIZED (as @Authenticated); a user without the
// role is FORBIDDEN.
func hasRoleDirective(ctx context.Context, _ interface{}, next graphql.Resolver, role string) (interface{}, error) {
	req := requestinfo.FromContext(ctx)

	if req.UserID == nil {
		return nil, xerrors.CustomError("You must be signed in to do that", "UNAUTHORIZED", "access denied")
	}

	if !req.HasRole(role) {
		return nil, xerrors.CustomError("You don't have permission to do that", "FORBIDDEN", fmt.Sprintf("missing role %q", role))
	}

	return next(ctx)
}
