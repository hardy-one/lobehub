// Package conversation is the top-level bounded context package. Its ports.go file is the
// only cross-domain surface; other contexts must import this package instead of
// its api, app, or store subpackages.
package conversation
