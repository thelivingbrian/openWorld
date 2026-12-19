package main

import (
	"fmt"
	"net/http"
)

func (app *App) homeHandler(w http.ResponseWriter, r *http.Request) {
	logger.Info().Msg("Home page accessed.") // Replace with metric
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	identifier, identifierFound := getUserIdFromSession(r)
	if identifierFound {
		fmt.Println(identifier)
		tmpl.ExecuteTemplate(w, "homepage-signed-in", struct{ ShowAdmin bool }{ShowAdmin: app.config.isAdminIdentifier(identifier)})
		return
	}
	tmpl.ExecuteTemplate(w, "homepage", app.config.guestsEnabled.Load())
}

func aboutHandler(w http.ResponseWriter, r *http.Request) {
	logger.Info().Msg("About page accessed.") // Metric > log
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	tmpl.ExecuteTemplate(w, "about", nil)
}
