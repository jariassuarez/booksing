package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/meilisearch/meilisearch-go"
)

type meiliDB struct {
	index *meilisearch.Index
}

var stopWords = []string{"a", "an", "and", "at", "by", "de", "een", "for", "het", "in", "of", "on", "or", "the", "to"}
var searchable = []string{"Title", "Author", "Series", "ISBN", "Publisher", "Language", "Format", "Description"}

func notFound(err error) bool {
	var apiErr *meilisearch.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func NewMeiliSearch(host, key, indexName string) (*meiliDB, error) {
	client := meilisearch.NewClient(meilisearch.ClientConfig{
		Host: strings.TrimRight(host, "/"), APIKey: key, Timeout: 30 * time.Second,
	})
	index, err := client.GetIndex(indexName)
	if notFound(err) {
		task, err := client.CreateIndex(&meilisearch.IndexConfig{Uid: indexName, PrimaryKey: "Hash"})
		if err != nil {
			return nil, err
		}
		if err := waitTask(client.Index(indexName), task.TaskUID); err != nil {
			return nil, err
		}
		index, err = client.GetIndex(indexName)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if index.PrimaryKey != "Hash" {
		return nil, fmt.Errorf("index %s needs primary key Hash, got %q", indexName, index.PrimaryKey)
	}
	settings, err := index.GetSettings()
	if err != nil {
		return nil, err
	}
	slices.Sort(settings.StopWords)
	if !slices.Equal(settings.StopWords, stopWords) || !slices.Equal(settings.SearchableAttributes, searchable) {
		task, err := index.UpdateSettings(&meilisearch.Settings{StopWords: stopWords, SearchableAttributes: searchable})
		if err != nil {
			return nil, err
		}
		if err := waitTask(index, task.TaskUID); err != nil {
			return nil, err
		}
	}
	return &meiliDB{index: index}, nil
}

// An accepted task can still fail or be canceled. Only success commits a batch.
func waitTask(index *meilisearch.Index, uid int64) error {
	deadline := time.Now().Add(5 * time.Minute)
	for delay := 10 * time.Millisecond; time.Now().Before(deadline); delay = min(delay*2, time.Second) {
		task, err := index.GetTask(uid)
		if err != nil {
			return err
		}
		switch task.Status {
		case meilisearch.TaskStatusSucceeded:
			return nil
		case meilisearch.TaskStatusEnqueued, meilisearch.TaskStatusProcessing:
			time.Sleep(delay)
		default:
			return fmt.Errorf("Meilisearch task %d %s: %s", uid, task.Status, task.Error.Message)
		}
	}
	return fmt.Errorf("Meilisearch task %d timed out", uid)
}

func (db *meiliDB) GetBookCount() (int64, error) {
	stats, err := db.index.GetStats()
	if err != nil {
		return 0, err
	}
	return stats.NumberOfDocuments, nil
}

func (db *meiliDB) GetBook(h string) (*importer.Book, error) {
	var book importer.Book
	err := db.index.GetDocument(h, nil, &book)
	if notFound(err) {
		return nil, ErrNotFound
	}
	return &book, err
}

func (db *meiliDB) AddBooks(books []importer.Book) error {
	task, err := db.index.AddDocuments(books)
	if err != nil {
		return err
	}
	return waitTask(db.index, task.TaskUID)
}

func (db *meiliDB) GetBooks(q string, limit, offset int64) (*SearchResult, error) {
	raw, err := db.index.SearchRaw(q, &meilisearch.SearchRequest{Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	var result struct {
		Hits  []importer.Book `json:"hits"`
		Total int64           `json:"estimatedTotalHits"`
	}
	if err := json.Unmarshal(*raw, &result); err != nil {
		return nil, err
	}
	return &SearchResult{Items: result.Hits, Total: result.Total}, nil
}
