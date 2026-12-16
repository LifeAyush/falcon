package parsing

import (
	"fmt"
	"log"
	"sync"

	"github.com/BurntSushi/toml"
)

// Config is the root TOML configuration.
type Config struct {
	Core     Core     `toml:"core"`
	LimitReq LimitReq `toml:"limitReq"`
	Proxy    Proxy    `toml:"proxy"`
}

type Core struct {
	Listen                int    `toml:"listen"`
	ApiPort               int    `toml:"apiport"`
	ApiHost               string `toml:"apihost"`
	LimitMaxConn          int    `toml:"limitMaxConn"`
	ReadTimeout           int    `toml:"readTimeout"`
	ReadHeaderTimeout     int    `toml:"readHeaderTimeout"`
	ResponseHeaderTimeout int    `toml:"responseHeaderTimeout"`
	WriteTimeout          int    `toml:"writeTimeout"`
	IdleTimeout           int    `toml:"idleTimeout"`
	EnableServerStats     bool   `toml:"enableServerStats"`
	EnablePprof           bool   `toml:"enablePprof"`
	HealthIntervalMs      int    `toml:"healthIntervalMs"`
	HealthTimeoutMs       int    `toml:"healthTimeoutMs"`
}

type LimitReq struct {
	Enable    bool `toml:"enable"`
	Interval  int  `toml:"interval"`
	Frequency int  `toml:"frequency"`
}

type Proxy struct {
	Routes []Route `toml:"routes"`
}

type Route struct {
	Endpoint string    `toml:"endpoint"`
	Match    int       `toml:"match"`
	Balancer int       `toml:"balancer"`
	Backends []Backend `toml:"backends"`
}

type Backend struct {
	Url        string `toml:"url"`
	VarName    string `toml:"varName"`
	Weight     uint32 `toml:"weight"`
	HealthPath string `toml:"healthPath"`
}

type File struct {
	FilePath string
}

var (
	config     Config
	once       sync.Once
	ConfigFile *File
)

func init() {
	ConfigFile = new(File)
}

// decodeFile reads the TOML file and fills in defaults. Keys falcon does not
// know are an error, so a typo cannot silently turn a setting off.
func decodeFile(path string, c *Config) error {
	md, err := toml.DecodeFile(path, c)
	if err != nil {
		return err
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		return fmt.Errorf("%s: unknown setting %q", path, unknown[0].String())
	}
	c.Core.applyDefaults()
	return nil
}

func GetConfig() *Config {
	once.Do(func() {
		if err := decodeFile(ConfigFile.FilePath, &config); err != nil {
			log.Fatal(err)
		}
	})
	return &config
}

// ResetForTest makes the next GetConfig read the file again.
func ResetForTest() {
	once = sync.Once{}
	config = Config{}
}
