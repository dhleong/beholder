package beholder

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	homedir "github.com/mitchellh/go-homedir"
)

var compendiums = map[string]string{
	"data.xml":        "https://raw.githubusercontent.com/storskegg/DnDAppFiles/master/Compendiums/Full%20Compendium.xml",
	"xgte-spells.xml": "https://raw.githubusercontent.com/storskegg/DnDAppFiles/master/Spells/XGtE%20Spells.xml",
}

// DataSource abstracts fetching and loading Entities
type DataSource interface {
	GetEntities() ([]Entity, error)
}

// NewDataSource creates a new default DataSource
func NewDataSource() (DataSource, error) {
	sources := make([]DataSource, 0, 3+len(compendiums))

	for localName, url := range compendiums {
		sources = append(sources, newNetworkDataSource(url, localName))
	}

	jsonRulesSource, err := NewJSONRulesSource()
	if err != nil {
		return nil, err
	}

	sources = append(sources,
		ConditionsDataSource,
		jsonRulesSource,
	)

	merged := MergeDataSources(sources...)
	withSpellLists := NewSpellListsSource(merged)

	return withSpellLists, nil
}

func newNetworkDataSource(url, localName string) *networkDataSource {
	relativePath := fmt.Sprintf("~/.config/beholder/%s", localName)
	localPath, err := homedir.Expand(relativePath)
	if err != nil {
		return nil
	}

	return &networkDataSource{
		URL:       url,
		localPath: localPath,
		parse:     ParseXML,
	}
}

type staticDataSource struct {
	entities []Entity
}

func (d *staticDataSource) GetEntities() ([]Entity, error) {
	return d.entities, nil
}

// NewStaticDataSource .
func NewStaticDataSource(entities []Entity) DataSource {
	return &staticDataSource{entities}
}

type networkDataSource struct {
	URL       string
	localPath string

	parse func(io.Reader) ([]Entity, error)
}

func (d *networkDataSource) GetEntities() ([]Entity, error) {
	f, err := os.Open(d.localPath)
	if os.IsNotExist(err) {
		return d.download()
	}
	if err != nil {
		return nil, err
	}

	entities, err := d.parse(bufio.NewReader(f))
	f.Close()
	if err == nil {
		return entities, nil
	}

	// Older versions could leave an incomplete file behind. Try once
	// to replace it, keeping the original if the refresh fails.
	entities, refreshErr := d.download()
	if refreshErr != nil {
		return nil, errors.Join(fmt.Errorf("failed to parse cached data source (%s): %w", d.localPath, err), refreshErr)
	}
	return entities, nil
}

func (d *networkDataSource) download() ([]Entity, error) {
	resp, err := http.Get(d.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch network data source (%s): %w", d.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch network data source (%s): %s", d.URL, resp.Status)
	}

	dir := filepath.Dir(d.localPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	out, err := os.CreateTemp(dir, ".beholder-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(out.Name())

	// Only publish a complete, parseable response. Close before renaming
	// so the cache can also be replaced on Windows.
	_, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return nil, fmt.Errorf("failed to save network data source (%s) to local cache (%s): %w", d.URL, d.localPath, err)
	}
	f, err := os.Open(out.Name())
	if err != nil {
		return nil, err
	}
	entities, err := d.parse(bufio.NewReader(f))
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to parse network data source (%s): %w", d.URL, err)
	}
	if err := os.Rename(out.Name(), d.localPath); err != nil {
		return nil, err
	}
	return entities, nil
}

type mergeDataSource struct {
	sources []DataSource
}

func (d *mergeDataSource) GetEntities() ([]Entity, error) {
	all := make([]Entity, 0)

	for _, s := range d.sources {
		result, err := s.GetEntities()
		if err != nil {
			return nil, err
		}

		all = append(all, result...)
	}

	return all, nil
}

// MergeDataSources creates a DataSource that combines the
// results of all the provided DataSource instances
func MergeDataSources(sources ...DataSource) DataSource {
	return &mergeDataSource{
		sources: sources,
	}
}
