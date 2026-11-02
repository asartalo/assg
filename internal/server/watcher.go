package server

import (
	"fmt"
	"log"
	"os"
	"path"
	"time"

	"codeberg.org/asartalo/assg/internal/utils"
	"github.com/bep/debounce"
	"github.com/fsnotify/fsnotify"
)

type RecursiveWatcher struct {
	watcher    *fsnotify.Watcher
	callback   func(name string)
	directory  string
	ignoreList map[string]bool
}

var commonIgnoreList = []string{
	".git",
	".sass-cache",
	"node_modules",
}

func NewRecursiveWatcher(directory string, ignore []string, callback func(name string)) (*RecursiveWatcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("new recursive watcher error: %w", err)
	}

	rWatcher := &RecursiveWatcher{
		watcher:    watcher,
		callback:   callback,
		directory:  directory,
		ignoreList: make(map[string]bool),
	}

	for _, toIgnore := range commonIgnoreList {
		rWatcher.ignoreList[toIgnore] = true
	}

	for _, toIgnore := range ignore {
		rWatcher.ignoreList[toIgnore] = true
	}

	rWatcher.watchDirectory(directory)
	rWatcher.start()

	return rWatcher, nil
}

func (r *RecursiveWatcher) watchDirectory(directory string) {
	err := r.watcher.Add(directory)
	if err != nil {
		log.Println(err)

		return
	}

	file, err := os.Open(directory)
	if err != nil {
		log.Println(err)

		return
	}

	defer func() {
		err = file.Close()
		if err != nil {
			log.Println(err)
		}
	}()

	files, err := file.Readdir(-1)
	if err != nil {
		log.Println(err)

		return
	}

	for _, f := range files {
		if f.IsDir() {
			if r.ignoreList[f.Name()] {
				continue
			}

			r.watchDirectory(path.Join(directory, f.Name()))
		}
	}
}

func (r *RecursiveWatcher) watchDirectoryIfCreated(event fsnotify.Event) {
	s, err := os.Stat(event.Name)
	if err != nil || s == nil || !s.IsDir() {
		return
	}

	if event.Op&fsnotify.Create == fsnotify.Create {
		r.watchDirectory(event.Name)
	}
}

func (r *RecursiveWatcher) start() {
	go func() {
		debouncer := debounce.New(100 * time.Millisecond)
		debouncedCallback := func(eventName string) {
			debouncer(func() {
				r.callback(eventName)
			})
		}

		for {
			select {
			case event := <-r.watcher.Events:
				r.watchDirectoryIfCreated(event)

				if event.Op&fsnotify.Remove == fsnotify.Remove {
					err := r.watcher.Remove(event.Name)
					if err != nil {
						log.Println("error:", err)
					}

					debouncedCallback(event.Name)
				} else if event.Op&fsnotify.Write == fsnotify.Write {
					debouncedCallback(event.Name)
				}

			case err := <-r.watcher.Errors:
				if err != nil {
					log.Println("error:", err)
				}
			}
		}
	}()
}

func (r *RecursiveWatcher) Close() error {
	return utils.WrapIfErr("recursive watcher error: %v", r.watcher.Close())
}
