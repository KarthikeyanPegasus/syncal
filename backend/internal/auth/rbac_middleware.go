// Package auth — RBAC middleware. SEC-7 FIX: enforces the rbac table.
package auth

import (
	"database/sql"
	"net/http"

	"github.com/gin-gonic/gin"
)

// RBACMiddleware checks that the authenticated tenant's user has the required role
// or permission before allowing the request to proceed.
//
// Usage:
//
//	router.DELETE("/accounts/:id", auth.APIKeyAuthMiddleware(db, rdb),
//	              auth.RBACMiddleware(db, "admin"), handler)
//
// The middleware reads tenant_id from the Gin context (set by APIKeyAuthMiddleware)
// and user_email from the X-User-Email header (set by the tenant's application).
func RBACMiddleware(db *sql.DB, requiredRole string) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenantID, exists := c.Get("tenant_id")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing tenant context"})
			c.Abort()
			return
		}

		userEmail := c.GetHeader("X-User-Email")
		if userEmail == "" {
			// No user-level RBAC header — allow if no per-user restriction is needed.
			// Callers should pass requiredRole="" to skip RBAC checks for service accounts.
			if requiredRole == "" {
				c.Next()
				return
			}
			c.JSON(http.StatusForbidden, gin.H{"error": "X-User-Email header required for this endpoint"})
			c.Abort()
			return
		}

		var role string
		err := db.QueryRowContext(c.Request.Context(), `
			SELECT role FROM rbac
			WHERE user_email = $1 AND tenant_id = $2
		`, userEmail, tenantID).Scan(&role)

		if err == sql.ErrNoRows {
			// No RBAC row = default user role.
			role = "user"
		} else if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "RBAC lookup failed"})
			c.Abort()
			return
		}

		if !hasRole(role, requiredRole) {
			c.JSON(http.StatusForbidden, gin.H{
				"error":         "insufficient permissions",
				"required_role": requiredRole,
				"your_role":     role,
			})
			c.Abort()
			return
		}

		c.Set("user_email", userEmail)
		c.Set("user_role", role)
		c.Next()
	}
}

// hasRole returns true when actualRole satisfies the requiredRole constraint.
// Role hierarchy: superadmin > admin > user
func hasRole(actualRole, requiredRole string) bool {
	if requiredRole == "" {
		return true
	}
	rank := map[string]int{"user": 1, "admin": 2, "superadmin": 3}
	return rank[actualRole] >= rank[requiredRole]
}

// HasPermission checks whether a tenant+user has a specific permission.
func HasPermission(db *sql.DB, tenantID, userEmail, permission string) bool {
	var count int
	_ = db.QueryRow(`
		SELECT COUNT(*) FROM rbac
		WHERE user_email = $1 AND tenant_id = $2 AND $3 = ANY(permissions)
	`, userEmail, tenantID, permission).Scan(&count)
	return count > 0
}
