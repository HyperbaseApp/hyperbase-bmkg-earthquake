package main

import (
	"bmkgearthquakecollector/collector"
	hyperbaseclient "bmkgearthquakecollector/hyperbase"
	"bmkgearthquakecollector/model"
	"context"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/mnaufalhilmym/goasync"

	_ "github.com/joho/godotenv/autoload"
)

func main() {
	hyperbaseBaseURL := os.Getenv("HYPERBASE_BASE_URL")

	hyperbaseAuthTokenID := uuid.MustParse(os.Getenv("HYPERBASE_AUTH_TOKEN_ID"))
	hyperbaseAuthToken := os.Getenv("HYPERBASE_AUTH_TOKEN")
	hyperbaseAuthCollectionID := uuid.MustParse(os.Getenv("HYPERBASE_AUTH_COLLECTION_ID"))
	hyperbaseAuthCredential := map[string]any{
		"username": os.Getenv("HYPERBASE_AUTH_CREDENTIAL_USERNAME"),
		"password": os.Getenv("HYPERBASE_AUTH_CREDENTIAL_PASSWORD"),
	}

	hyperbaseProjectID := uuid.MustParse(os.Getenv("HYPERBASE_PROJECT_ID"))
	hyperbaseCollectionID := uuid.MustParse(os.Getenv("HYPERBASE_COLLECTION_ID"))

	schedulerInterval, err := time.ParseDuration(os.Getenv("SCHEDULER_INTERVAL"))
	if err != nil {
		panic(err)
	}

	hyperbase := hyperbaseclient.New(hyperbaseBaseURL)
	hyperbaseProject := hyperbase.SetProject(hyperbaseProjectID)
	hyperbaseCollection := hyperbaseProject.SetCollection(hyperbaseCollectionID)

	s := &syncer{
		login: func() error {
			return hyperbase.Authenticate(
				hyperbaseAuthTokenID,
				hyperbaseAuthToken,
				hyperbaseAuthCollectionID,
				hyperbaseAuthCredential,
			)
		},
		insert: hyperbaseCollection.InsertOne,
		stored: map[time.Time]struct{}{},
	}

	scheduler(schedulerInterval, s)
}

func scheduler(d time.Duration, s *syncer) {
	ticker := time.NewTicker(d)
	defer ticker.Stop()

	for {
		log.Println("Scheduled to run at", time.Now().Add(d))
		<-ticker.C // Waiting for the next schedule to run

		s.save(fetch())
	}
}

// fetch returns the earthquakes of every BMKG source that could be read.
func fetch() []map[string]any {
	autoGempaTask := goasync.Spawn(func(ctx context.Context) (*model.AutoGempaModel, error) {
		return collector.AutoGempa()
	})
	gempaTerkiniTask := goasync.Spawn(func(ctx context.Context) (*model.DataModel, error) {
		return collector.GempaTerkini()
	})
	gempaDirasakanTask := goasync.Spawn(func(ctx context.Context) (*model.DataModel, error) {
		return collector.GempaDirasakan()
	})

	var records []map[string]any

	if data, err := autoGempaTask.Await(context.Background()); err != nil {
		log.Println("Failed to fetch autogempa data:", err)
	} else {
		records = append(records, data.ToMap())
	}
	if data, err := gempaTerkiniTask.Await(context.Background()); err != nil {
		log.Println("Failed to fetch gempaterkini data:", err)
	} else {
		records = append(records, data.ToSliceOfMap()...)
	}
	if data, err := gempaDirasakanTask.Await(context.Background()); err != nil {
		log.Println("Failed to fetch gempadirasakan data:", err)
	} else {
		records = append(records, data.ToSliceOfMap()...)
	}

	return records
}
