package api

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cloudevents/sdk-go/v2/event"
	cloudeventprovider "github.com/eclipse-xfsc/cloud-event-provider"
	messaging "github.com/eclipse-xfsc/nats-message-library"
	"github.com/eclipse-xfsc/nats-message-library/common"
	"github.com/eclipse-xfsc/statuslist-service/internal/config"
	"github.com/eclipse-xfsc/statuslist-service/internal/database"
	"github.com/eclipse-xfsc/statuslist-service/internal/entity"
	"github.com/google/uuid"
	"github.com/klauspost/compress/gzip"
	log "github.com/sirupsen/logrus"
)

var statusConf *config.StatusListConfiguration
var db database.DbConnection

type VerifyCredentialPayload struct {
	Credential []byte `json:"credential"`
}

func handle(ctx context.Context, event event.Event) (*event.Event, error) {

	switch event.Type() {
	case messaging.TopicStatusData:
		return handleCreate(ctx, event)
	case messaging.TopicStatusDataVerify:
		return handleVerify(ctx, event)
	default:
		return nil, fmt.Errorf("unsupported event type: %s", event.Type())
	}

}

func createStatusEvent(rep messaging.CreateStatusListEntryReply) (*event.Event, error) {
	answerData, err := json.Marshal(rep)
	if err != nil {
		return nil, err
	}

	answerEvent, err := cloudeventprovider.NewEvent(
		"status-list-service",
		messaging.EventTypeStatus,
		answerData,
	)
	if err != nil {
		return nil, err
	}

	return &answerEvent, nil
}

func handleCreate(ctx context.Context, event event.Event) (*event.Event, error) {
	var eventData messaging.CreateStatusListEntryRequest
	if err := json.Unmarshal(event.Data(), &eventData); err != nil {
		log.Error(err)
		return nil, err
	}

	log.Infof("new create event: %v", eventData)

	statusData, err := db.AllocateIndexInCurrentList(ctx, database.AllocateStatusListEntryRequest{
		TenantID:       eventData.TenantId,
		Origin:         eventData.Origin,
		Key:            eventData.Key,
		DID:            eventData.DID,
		Namespace:      eventData.Namespace,
		Group:          eventData.Group,
		Type:           eventData.Type,
		Purpose:        eventData.Purpose,
		ExpirationDate: eventData.ExpirationDate,
	})

	if err != nil {
		log.Error(err)

		rep := messaging.CreateStatusListEntryReply{
			Reply: common.Reply{
				TenantId:  eventData.TenantId,
				RequestId: eventData.RequestId,
				Error:     buildCommonError(err),
			},
		}

		return createStatusEvent(rep)
	}

	rep := messaging.CreateStatusListEntryReply{
		Reply: common.Reply{
			TenantId:  eventData.TenantId,
			RequestId: eventData.RequestId,
			Error:     nil,
		},
		ListId:    statusData.ListId,
		Index:     statusData.Index,
		StatusUrl: strings.TrimRight(eventData.Origin, "/") + "/" + statusData.StatusUrl,
		Purpose:   purposeOrDefault(eventData.Purpose),
		Type:      typeOrDefault(eventData.Type),
	}

	return createStatusEvent(rep)
}

func handleVerify(ctx context.Context, event event.Event) (*event.Event, error) {
	timeout := statusConf.VerifyTimeout
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var eventData messaging.VerifyStatusListEntryRequest
	if err := json.Unmarshal(event.Data(), &eventData); err != nil {
		log.Error(err)
		return nil, err
	}

	log.Infof("new verify event: %v", eventData)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, eventData.StatusUrl, nil)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	accept := verifyStatusListAccept(eventData.Type)
	request.Header.Set("Accept", accept)

	res, err := http.DefaultClient.Do(request)
	if err != nil {
		log.Error(err)
		return nil, err
	}
	defer res.Body.Close()

	respBody, err := io.ReadAll(res.Body)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	if res.StatusCode != http.StatusOK {
		return nil, errors.New("retrieve status list error. result was: " + string(respBody) + " " + res.Status)
	}

	verPayload := VerifyCredentialPayload{Credential: respBody}
	verPayloadBytes, err := json.Marshal(verPayload)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, signerVerifyURL(statusConf.SignerUrl), bytes.NewBuffer(verPayloadBytes))
	if err != nil {
		log.Error(err)
		return nil, err
	}

	req.Header.Add("Content-Type", "application/json")
	req.Header.Add("x-namespace", eventData.Namespace)
	req.Header.Add("x-group", eventData.Group)
	format := "ldp_vc"
	if accept == "application/statuslist+jwt" {
		format = "statuslist+jwt"
	}
	req.Header.Set("x-format", format)

	verRes, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Error(err)
		return nil, err
	}
	defer verRes.Body.Close()

	verRespBody, err := io.ReadAll(verRes.Body)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	if verRes.StatusCode != http.StatusOK {
		return nil, errors.New("signer service call error. result was: " + string(verRespBody) + " " + verRes.Status)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(verRespBody, &result); err != nil {
		log.Error(err)
		return nil, err
	}

	valid, ok := result["valid"].(bool)
	if !ok || !valid {
		return nil, errors.New("credential verification failed")
	}

	contentType := res.Header.Get("Content-Type")
	if contentType == "" {
		contentType = accept
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != accept {
		return nil, errors.New("unexpected status list content type")
	}
	if format == "statuslist+jwt" {
		if err := validateTokenStatusSubject(respBody, eventData.StatusUrl); err != nil {
			return nil, err
		}
	}

	bitstring, err := decodeVerifiedStatusList(respBody, contentType)
	if err != nil {
		log.Error(err)
		return nil, err
	}
	if eventData.Index < 0 || eventData.Index >= len(bitstring)*8 {
		return nil, errors.New("status index outside list")
	}

	hasher := sha256.New()
	hasher.Write([]byte(eventData.StatusUrl))
	cacheID := hex.EncodeToString(hasher.Sum(nil))

	if err := db.CacheList(ctx, cacheID, bitstring); err != nil {
		log.Error(err)
		return nil, err
	}

	list := entity.List{
		List: bitstring,
	}

	rep := messaging.VerifyStatusListEntryReply{
		Reply: common.Reply{
			TenantId:  eventData.TenantId,
			RequestId: eventData.RequestId,
			Error:     nil,
		},
		Revocated: list.CheckBitAtIndex(eventData.Index),
		Suspended: false,
	}

	answerData, err := json.Marshal(rep)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	answerEvent, err := cloudeventprovider.NewEvent("status-list-service", messaging.EventTypeStatus, answerData)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	return &answerEvent, nil
}

func signerVerifyURL(base string) string {
	base = strings.TrimRight(base, "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base + "/credential/verify"
}

// Called only after the configured Signer has verified the JWT. A response for
// another list must not be interpreted as the requested credential's status.
func validateTokenStatusSubject(body []byte, expected string) error {
	parts := strings.Split(strings.TrimSpace(string(body)), ".")
	if len(parts) != 3 {
		return errors.New("invalid status list JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	var claims struct {
		Subject    string `json:"sub"`
		StatusList struct {
			Bits int `json:"bits"`
		} `json:"status_list"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return err
	}
	if claims.Subject != expected {
		return errors.New("status list subject does not match requested URL")
	}
	// This service's reply contract represents boolean revocation, not arbitrary
	// multi-bit application status codes.
	if claims.StatusList.Bits != 1 {
		return errors.New("unsupported status list entry width")
	}
	return nil
}

func verifyStatusListAccept(listType string) string {
	value := strings.ToLower(strings.TrimSpace(listType))

	switch value {
	case "tokenstatuslist", "tokenstatuslistcredential", "jwtstatuslist", "statuslist+jwt":
		return "application/statuslist+jwt"
	default:
		return "application/vc+ld+json"
	}
}

func decodeVerifiedStatusList(body []byte, contentType string) ([]byte, error) {
	mediaType := strings.TrimSpace(contentType)
	if parsed, _, err := mime.ParseMediaType(mediaType); err == nil {
		mediaType = parsed
	}

	if strings.EqualFold(mediaType, "application/statuslist+jwt") {
		return decodeTokenStatusList(body)
	}

	return decodeCredentialStatusList(body)
}

func decodeTokenStatusList(body []byte) ([]byte, error) {
	parts := strings.Split(strings.TrimSpace(string(body)), ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid status list JWT")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode status list JWT payload: %w", err)
	}

	var payload struct {
		StatusList struct {
			List string `json:"lst"`
		} `json:"status_list"`
	}
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return nil, fmt.Errorf("decode status list JWT payload JSON: %w", err)
	}
	if payload.StatusList.List == "" {
		return nil, errors.New("status_list.lst not found")
	}

	compressedList, err := base64.RawURLEncoding.DecodeString(payload.StatusList.List)
	if err != nil {
		return nil, fmt.Errorf("decode status_list.lst: %w", err)
	}

	zr, err := zlib.NewReader(bytes.NewReader(compressedList))
	if err != nil {
		return nil, fmt.Errorf("open zlib status list: %w", err)
	}
	defer zr.Close()

	bitstring, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read zlib status list: %w", err)
	}

	// Token Status Lists pack entries LSB first; the existing database/entity
	// representation is MSB first. Convert at the wire boundary, not in storage.
	for i := range bitstring {
		bitstring[i] = bits.Reverse8(bitstring[i])
	}
	return bitstring, nil
}

func decodeCredentialStatusList(body []byte) ([]byte, error) {
	var cred map[string]interface{}
	if err := json.Unmarshal(body, &cred); err != nil {
		return nil, err
	}

	credentialSubject, ok := cred["credentialSubject"].(map[string]interface{})
	if !ok {
		return nil, errors.New("credentialSubject not found")
	}

	encodedList, ok := credentialSubject["encodedList"].(string)
	if !ok {
		return nil, errors.New("encodedList not found")
	}

	// Strip the multibase prefix only for the W3C v1.0 representation.
	// Legacy StatusList2021 uses unprefixed base64url.
	if subjectType, _ := credentialSubject["type"].(string); subjectType == "BitstringStatusList" {
		if !strings.HasPrefix(encodedList, "u") {
			return nil, errors.New("BitstringStatusList encodedList requires multibase base64url prefix u")
		}
		encodedList = strings.TrimPrefix(encodedList, "u")
	}

	compressedList, err := base64.RawURLEncoding.DecodeString(encodedList)
	if err != nil {
		return nil, err
	}

	gzreader, err := gzip.NewReader(bytes.NewReader(compressedList))
	if err != nil {
		return nil, err
	}
	defer gzreader.Close()

	bitstring, err := io.ReadAll(gzreader)
	if err != nil {
		return nil, err
	}

	return bitstring, nil
}

func StartMessaging(conf *config.StatusListConfiguration, group *sync.WaitGroup, databaseConn *database.Database) {
	defer group.Done()

	statusConf = conf
	db = databaseConn

	client, err := cloudeventprovider.New(
		cloudeventprovider.Config{
			Protocol: cloudeventprovider.ProtocolTypeNats,
			Settings: conf.Nats,
		},
		cloudeventprovider.ConnectionTypeRep,
		conf.Topic,
	)
	if err != nil {
		panic(err)
	}
	defer client.Close()

	if err := client.ReplyCtx(context.Background(), handle); err != nil {
		panic(err)
	}
}

func buildCommonError(err error) *common.Error {
	if err == nil {
		return nil
	}

	return &common.Error{
		Id:     uuid.NewString(),
		Status: 400,
		Msg:    err.Error(),
	}
}

func typeOrDefault(value string) string {
	if value == "" {
		return "StatusList2021"
	}
	return value
}

func purposeOrDefault(value string) string {
	if value == "" {
		return "revocation"
	}
	return value
}
