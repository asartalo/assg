package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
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

type LrWrap struct {
	lr            *lrserver.Server
	serverStarted bool
	ReadyCh       chan bool
}

func (l *LrWrap) ListenAndServe() error {
	<-l.ReadyCh
	return l.lr.ListenAndServe()
}

func (l *LrWrap) Reload(file string) {
	if l.serverStarted {
		l.lr.Reload(file)
	}
}

type Server struct {
	Config  *config.Config
	SrcDir  string
	done    chan bool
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

func createLiveReloadServer() *LrWrap {
	return &LrWrap{
		lr:      lrserver.New(lrserver.DefaultName, lrserver.DefaultPort),
		ReadyCh: make(chan bool),
	}
}

func (s *Server) createServerBuilder(config *config.Config) func() {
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

	errJoin := func(newErr error) {
		err = errors.Join(newErr, err)
	}

	logJoinErr := func(err error, fmt string) {
		if err != nil {
			errJoin(err)
			if fmt != "" {
				log.Printf(fmt, err)
			} else {
				log.Println(err)
			}
		}
	}

	serveDirectory := config.OutputDirectory

	lr := createLiveReloadServer()
	go func() {
		errJoin(lr.ListenAndServe())
	}()

	ignoreList := append([]string{serveDirectory}, config.ServerConfig.WatchIgnore...)
	log.Printf("Ignoring: %v\n", ignoreList)

	buildIt := s.createServerBuilder(config)
	watcher, err := NewRecursiveWatcher(srcDir, ignoreList, func(eventName string) {
		buildIt()
		if eventName != "" {
			lr.Reload(eventName)
		}
	})

	if err != nil {
		return err
	}

	defer func() {
		errJoin(watcher.Close())
	}()
	srv := s.createMainServer(config)

	buildIt()
	log.Println("Initial build done")
	ready <- true

	go func() {
		log.Printf("Serving %s on HTTP port: %d\n", serveDirectory, config.ServerConfig.Port)
		lr.ReadyCh <- true
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logJoinErr(err, "")
		}
	}()

	<-s.done
	log.Println("Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	cleanupFn := func() {
		// extra handling here
		logJoinErr(watcher.Close(), "Failed to close watcher cleanly:%v+")

		log.Println("Cleaning up...")
		logJoinErr(os.RemoveAll(serveDirectory), "Unable to clear serve directory:%v+")

		cancel()
	}

	defer cleanupFn()

	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logJoinErr(err, "Server Shutdown Failed:%+v")
	}

	return err
}

func (s *Server) Stop() {
	s.done <- true
}
