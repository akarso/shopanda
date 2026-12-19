package postgres

// maxGridLimit is the largest page an admin grid repository serves: the
// admin Per page goes up to 200 (PR-2152, httpx.MaxAdminPaginationLimit).
// Public lists are capped at 100 before they reach the repository.
const maxGridLimit = 200
