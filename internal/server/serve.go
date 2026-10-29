package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"codeberg.org/asartalo/assg/internal/config"
	"codeberg.org/asartalo/assg/internal/generator"
	"github.com/jaschaephraim/lrserver"
)

func buildForServer(config *config.Config, now time.Time, verbose bool) error {
	log.Println("Building site...")
	gen, err := generator.New(config, verbose)
	if err != nil {
		return err
	}

	err = gen.Build(now)
	if err != nil {
		return err
	}

	return nil
}

type Server struct {
	Config  *config.Config
	SrcDir  string
	done    chan bool
	startMu sync.Mutex
	verbose bool
}

func NewServer(srcDir string, includeDrafts bool, verbose bool) (*Server, error) {
	config, err := LoadServeConfiguration(srcDir, includeDrafts)
	if err != nil {
		return nil, err
	}

	return &Server{
		Config:  config,
		SrcDir:  srcDir,
		done:    make(chan bool),
		verbose: verbose,
	}, nil
}

func createLiveReloadServer() *lrserver.Server {
	return lrserver.New(lrserver.DefaultName, lrserver.DefaultPort)
}

func (s *Server) createServerBuilder(config *config.Config, lr *lrserver.Server) func() {
	return func() {
		err := buildForServer(config, time.Now(), s.verbose)
		if err != nil {
			// Build errors only need to be logged
			log.Println(err)
		}
	}
}

func (s *Server) createMainServer(config *config.Config) *http.Server {
	fileServer := http.FileServer(http.Dir(config.OutputDirectory))
	mux := http.NewServeMux()
	mux.Handle("/", fileServer)

	port := fmt.Sprintf("%d", config.ServerConfig.Port)
	srv := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
	}

	return srv
}

func (s *Server) Start(ready chan bool) error {
	srcDir := s.SrcDir
	config, err := LoadServeConfiguration(srcDir, s.Config.IncludeDrafts)
	if err != nil {
		return err
	}

	serveDirectory := config.OutputDirectory

	lr := createLiveReloadServer()
	go func() {
		err = errors.Join(lr.ListenAndServe(), err)
	}()

	s.startMu.Lock()
	serverStarted := false
	s.startMu.Unlock()

	buildIt := s.createServerBuilder(config, lr)

	ignoreList := append([]string{}, config.OutputDirectory)
	ignoreList = append(ignoreList, config.ServerConfig.WatchIgnore...)
	log.Printf("Ignoring: %v\n", ignoreList)
	watcher, err := NewRecursiveWatcher(srcDir, ignoreList, func(eventName string) {
		buildIt()
		s.startMu.Lock()
		defer s.startMu.Unlock()
		if serverStarted && eventName != "" {
			lr.Reload(eventName)
		}
	})

	if err != nil {
		return err
	}

	defer func() {
		err = errors.Join(watcher.Close(), err)
	}()
	srv := s.createMainServer(config)

	buildIt()

	log.Println("Initial build done")
	ready <- true

	go func() {
		log.Printf("Serving %s on HTTP port: %d\n", serveDirectory, config.ServerConfig.Port)
		s.startMu.Lock()
		serverStarted = true
		s.startMu.Unlock()
		err = srv.ListenAndServe()
		if err != nil && err != http.ErrServerClosed {
			log.Println(err)
		}
	}()

	<-s.done
	log.Println("Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer func() {
		// extra handling here
		err := watcher.Close()
		if err != nil {
			log.Fatalf("Failed to close watcher cleanly:%v+", err)
		}
		log.Println("Cleaning up...")
		err = os.RemoveAll(serveDirectory)
		if err != nil {
			log.Fatalf("Unable to clear serve directory:%v+", err)
		}

		cancel()
	}()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server Shutdown Failed:%+v", err)
	}

	return err
}

func (s *Server) Stop() {
	s.done <- true
}
