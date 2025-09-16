package main

import (
	"fmt"
	"log"
	"time"
	"net"
	"os"
	"slices"
	"net/url"
	"strings"

	"github.com/spf13/pflag"

	"net/http"
	"github.com/gorilla/feeds"
	"github.com/gorilla/mux"

	_ "github.com/mattn/go-sqlite3"
	"database/sql"
	"io/ioutil"
	"context"

	"mqtt2rss/db"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)


func addressToURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}

	// Default to localhost if host is empty
	if host == "" {
		host = "localhost"
	}

	// Default HTTP port, don't include it in the URL
	if port == "80" {
		return fmt.Sprintf("http://%s", host), nil
	}

	return fmt.Sprintf("http://%s:%s", host, port), nil
}

func getEnvOrDefault(envKey, defaultVal string) string {
	if val, found := os.LookupEnv(envKey); found {
		return val
	}
	return defaultVal
}

func main() {
	var topicStr string
	var addr string
	var canonicalUrl string
	var mqttUrl string


	defaultAddr := getEnvOrDefault("ADDR", ":80")
	defaultCanonicalUrl := getEnvOrDefault("CANONICAL_URL", "")
	defaultMqttUrl := getEnvOrDefault("MQTT_SERVER", "mqtt://test.mosquitto.org:1883")
	defaultTopics := getEnvOrDefault("TOPICS", "test/topic3")

	pflag.StringVarP(&topicStr, "topic", "t", defaultTopics, "MQTT topic(s) to subscribe to (colon-delimited)")
	pflag.StringVarP(&addr, "addr", "a", defaultAddr, "HTTP server address (ip/hostname + port)")
	pflag.StringVar(&canonicalUrl, "url", defaultCanonicalUrl, "Canonical URL")
	pflag.StringVarP(&mqttUrl, "mqtt-server", "m", defaultMqttUrl, "mqtt url")
	pflag.Parse()

	topics := strings.Split(topicStr, ":")

	if canonicalUrl == "" {
		canonicalUrl, _ = addressToURL(addr)
	}

	topicChan := setupMQTT(mqttUrl, topics)

	q := initDb("messages.db")

	ctx := context.Background()

	go func() {
		for msg := range topicChan {
			err := q.SaveMessage(ctx, db.SaveMessageParams{
				Topic:     msg.Topic(),
				Payload:   string(msg.Payload()), // assume they're not files for now
				Timestamp: time.Now(),
			})
			if err != nil {
				log.Printf("error saving to db: %v", err)
			}
		}
	}()

	r := mux.NewRouter()

	r.HandleFunc("/{topic:.*}.rss", func(w http.ResponseWriter, r *http.Request) {
		topic := mux.Vars(r)["topic"]

		if !slices.Contains(topics, topic) {
			http.NotFound(w, r)
			return
		}

		messages, err := q.GetLatestMessages(ctx, db.GetLatestMessagesParams{
			Topic: topic,
			Limit: 10,
		})
		if err != nil {
			http.Error(w, "Error generating RSS", http.StatusInternalServerError)
			return
		}

		items := make([]*feeds.Item, len(messages))
		for i, msg := range messages {
			items[i] = messageToFeedItem(msg)
		}


		rss, err := generateFeed(topic, canonicalUrl, items)

		if err != nil {
			http.Error(w, "Error generating RSS", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(rss))
	})

	log.Printf("Server started at %s", canonicalUrl)
	log.Fatal(http.ListenAndServe(addr, r))
}

// rss stuff

func isValidUrl(str string) bool {
    u, err := url.Parse(str)
    if err != nil || u.Scheme == "" || u.Host == "" {
        return false
    }
    return true
}

func messageToFeedItem(msg db.Message) *feeds.Item {
	var link feeds.Link
	if isValidUrl(msg.Payload) {
		link = feeds.Link{Href: msg.Payload}
	} else {
		link = feeds.Link{Href: ""}
	}
	return &feeds.Item{
		Title:       msg.Topic,
		Description: msg.Payload,
		Link:        &link,
		Created:     msg.Timestamp,
		Id:          fmt.Sprintf("%d", msg.ID),
	}
}

func generateFeed(topic string, canonicalUrl string, items []*feeds.Item) (string, error) {
	var feed = feeds.Feed{
		Title:       fmt.Sprintf("%s Feed", topic),
		Link:        &feeds.Link{Href: fmt.Sprintf("%s/%s.rss", canonicalUrl, topic)},
		Description: fmt.Sprintf("Latest updates in %s", topic),
		Author:      &feeds.Author{Name: "Your Site", Email: "contact@example.com"},
		Created:     time.Now(),
		Items:       items,
	}

	return feed.ToRss()
}


// mqtt stuff

func setupMQTT(mqttUrl string, topics []string) chan mqtt.Message {
	ch := make(chan mqtt.Message, 100)

	opts := mqtt.NewClientOptions().
		AddBroker(mqttUrl).
		SetClientID("mqtt2rss").
		SetConnectTimeout(5 * time.Second)

	client := mqtt.NewClient(opts)

	if token := client.Connect(); token.Wait() && token.Error() != nil {
		log.Fatal("MQTT connect error:", token.Error())
	}

	for _, topic := range topics {
		if token := client.Subscribe(topic, 0, func(_ mqtt.Client, msg mqtt.Message) { ch <- msg }); token.Wait() && token.Error() != nil {
			log.Printf("Failed to subscribe to %s: %v", topic, token.Error())
		}
	}

	return ch
}

// db stuff

//go:generate sqlc generate

func initDb(dbPath string) *db.Queries {
	sqliteDB, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		log.Fatalf("failed to open sqlite: %v", err)
	}

	schemaSQL, err := ioutil.ReadFile("db/schema.sql") // adjust path as needed
	if err != nil {
		log.Fatalf("failed to read db/schema.sql: %v", err)
	}

	if _, err := sqliteDB.Exec(string(schemaSQL)); err != nil {
		log.Fatalf("failed to exec schema: %v", err)
	}

	return db.New(sqliteDB)
}
