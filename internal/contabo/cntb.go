package contabo

import (
	"fmt"
	"os"

	"go.yaml.in/yaml/v3"
)

// CntbFile is what the provider needs from the configuration file of cntb,
// Contabo's command line tool (~/.cntb.yaml), so that someone who has set up
// cntb does not have to hand the same credentials over a second time.
type CntbFile struct {
	Credentials Credentials
	TokenURL    string
	BaseURL     string
}

// ReadCntbFile returns the zero value when the file does not exist. Its errors
// name the file but never quote from it, because it holds the credentials in
// plain text.
func ReadCntbFile(path string) (CntbFile, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return CntbFile{}, nil
	}
	if err != nil {
		return CntbFile{}, err
	}
	var file struct {
		API          string `yaml:"api"`
		TokenURL     string `yaml:"oauth2-tokenurl"`
		ClientID     string `yaml:"oauth2-clientid"`
		ClientSecret string `yaml:"oauth2-client-secret"`
		User         string `yaml:"oauth2-user"`
		Password     string `yaml:"oauth2-password"`
	}
	if yaml.Unmarshal(raw, &file) != nil {
		return CntbFile{}, fmt.Errorf("%s is not valid YAML", path)
	}
	return CntbFile{
		Credentials: Credentials{
			ClientID:     file.ClientID,
			ClientSecret: file.ClientSecret,
			Username:     file.User,
			Password:     file.Password,
		},
		TokenURL: file.TokenURL,
		BaseURL:  file.API,
	}, nil
}
