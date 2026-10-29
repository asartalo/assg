#!/bin/sh

echo "Testing..." &&
  go test ./... &&

  echo "\nLinting..." &&
  golangci-lint run &&

  echo "\nBuilding..." &&
  go build -o ./dist &&
  echo "DONE"

