package main

import "github.com/brennanMKE/Shotcaller/internal/version"

// Version is the app's version, for the page to show.
func (s *Service) Version() string { return version.Version }
