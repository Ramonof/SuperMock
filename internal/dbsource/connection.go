// Package dbsource describes connections to external test data.
package dbsource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/lib/pq"
	mssql "github.com/microsoft/go-mssqldb"
	go_ora "github.com/sijms/go-ora/v2"
)

type Config struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	Username string `json:"username"`
	SSLMode  string `json:"sslMode"`
}
type Connection struct {
	ID string `json:"id"`
	Config
}
type Input struct {
	Config
	Password string `json:"password"`
}

var ErrConnectionName = errors.New("database connection name is already in use")
var ErrPasswordRequired = errors.New("provide a password for a new or changed database destination")
var ErrConnectionUsed = errors.New("database connection is in use")
var connectionID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func ValidID(s string) bool { return connectionID.MatchString(s) }

var oracleService = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.#$-]*$`)
var dnsLabel = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func validHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (c *Config) Validate() error {
	for _, s := range []string{c.Name, c.Database, c.Username} {
		if strings.TrimSpace(s) == "" || len(s) > 255 || strings.ContainsAny(s, "\x00\r\n") {
			return errors.New("provide a name, database and username of at most 255 bytes")
		}
	}
	if c.Driver != "postgresql" && c.Driver != "mysql" && c.Driver != "sqlserver" && c.Driver != "oracle" {
		return errors.New("supported database drivers are postgresql, mysql, sqlserver and oracle")
	}
	if c.Driver == "oracle" && (!oracleService.MatchString(c.Database) || strings.EqualFold(c.Username, "SYS")) {
		return errors.New("provide an Oracle service name and a non-SYS username")
	}
	if !validHost(c.Host) || c.Port < 1 || c.Port > 65535 {
		return errors.New("provide a database hostname and TCP port")
	}
	if c.SSLMode == "" {
		c.SSLMode = "verify-full"
	}
	if c.SSLMode != "verify-full" && c.SSLMode != "disable" {
		return errors.New("sslMode must be verify-full or disable")
	}
	return nil
}

func (c Config) SameDestination(b Config) bool {
	return c.Driver == b.Driver && strings.EqualFold(c.Host, b.Host) && c.Port == b.Port && c.Username == b.Username && c.Database == b.Database && c.SSLMode == b.SSLMode
}

// Open creates a short-lived handle. Callers own the handle and their request deadline.
func (c Config) Open(password string) (*sql.DB, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	var connector driver.Connector
	var err error
	if c.Driver == "oracle" {
		target := url.URL{Scheme: "oracle", Host: addr, User: url.UserPassword(c.Username, password), Path: "/" + c.Database}
		target.RawQuery = url.Values{"SSL": {strconv.FormatBool(c.SSLMode == "verify-full")}, "SSL VERIFY": {"true"}, "CONNECTION TIMEOUT": {"5"}, "READ TIMEOUT": {"5"}}.Encode()
		connector = go_ora.NewConnector(target.String())
	} else if c.Driver == "sqlserver" {
		target := url.URL{Scheme: "sqlserver", Host: addr, User: url.UserPassword(c.Username, password)}
		encrypt := "true"
		if c.SSLMode == "disable" {
			encrypt = "disable"
		}
		opts := url.Values{"database": {c.Database}, "encrypt": {encrypt}, "TrustServerCertificate": {"false"}, "connection timeout": {"5"}, "dial timeout": {"5"}, "app name": {"SuperMock data source"}}
		target.RawQuery = opts.Encode()
		connector, err = mssql.NewConnector(target.String())
	} else if c.Driver == "mysql" {
		cfg := mysql.NewConfig()
		cfg.Net, cfg.Addr, cfg.User, cfg.Passwd, cfg.DBName = "tcp", addr, c.Username, password, c.Database
		cfg.Timeout = 5 * time.Second
		if c.SSLMode == "verify-full" {
			cfg.TLSConfig = "true"
		}
		connector, err = mysql.NewConnector(cfg)
	} else {
		target := url.URL{Scheme: "postgresql", Host: addr, Path: "/" + c.Database, User: url.UserPassword(c.Username, password)}
		opts := url.Values{"sslmode": {c.SSLMode}, "connect_timeout": {"5"}, "application_name": {"SuperMock data source"}}
		target.RawQuery = opts.Encode()
		connector, err = pq.NewConnector(target.String())
	}
	if err != nil {
		return nil, errors.New("invalid database connection settings")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	return db, nil
}

func (c Config) Test(ctx context.Context, password string) error {
	db, err := c.Open(password)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return db.PingContext(ctx)
}
