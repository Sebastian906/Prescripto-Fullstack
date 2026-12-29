package llm

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// MongoStore persists the monthly spend in the llm_usage collection, one
// document per month (_id = "YYYY-MM"). It lives in CHAT_DB, never in the
// backend database.
type MongoStore struct {
	coll *mongo.Collection
}

func NewMongoStore(coll *mongo.Collection) *MongoStore {
	return &MongoStore{coll: coll}
}

// Reserve performs a conditional $inc: the update matches only while the
// reservation still fits. When it does not match, the upsert tries to insert
// a duplicate _id, so a duplicate-key error is the "over budget" signal.
func (s *MongoStore) Reserve(ctx context.Context, month string, usd, limit float64) (bool, error) {
	if usd < 0 || usd > limit {
		// A single reservation larger than the cap must never reach an upsert:
		// the conditional filter cannot constrain a newly inserted document.
		return false, nil
	}
	filter := bson.M{"_id": month, "spent": bson.M{"$lte": limit - usd}}
	update := bson.M{
		"$inc":         bson.M{"spent": usd},
		"$setOnInsert": bson.M{"limitUSD": limit},
	}
	res, err := s.coll.UpdateOne(ctx, filter, update, options.Update().SetUpsert(true))
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return false, nil
		}
		return false, err
	}
	return res.MatchedCount > 0 || res.UpsertedCount > 0, nil
}

func (s *MongoStore) Adjust(ctx context.Context, month string, delta float64) error {
	_, err := s.coll.UpdateOne(ctx, bson.M{"_id": month}, bson.M{"$inc": bson.M{"spent": delta}})
	return err
}

// Spent returns the recorded spend for month ("YYYY-MM"), or 0 when the
// month has no document yet.
func (s *MongoStore) Spent(ctx context.Context, month string) (float64, error) {
	var doc struct {
		Spent float64 `bson:"spent"`
	}
	err := s.coll.FindOne(ctx, bson.M{"_id": month}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return doc.Spent, nil
}
