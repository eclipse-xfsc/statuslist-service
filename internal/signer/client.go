package signer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	cloudeventprovider "github.com/eclipse-xfsc/cloud-event-provider"
	messaging "github.com/eclipse-xfsc/nats-message-library"
	"github.com/eclipse-xfsc/nats-message-library/common"
	"github.com/eclipse-xfsc/statuslist-service/internal/config"
	"github.com/google/uuid"
)

// tokenClaims builds the claims of a Status List Token (Token Status List,
// Section 5.1). sub is the URI of the list. iss is the DID whose key signs the
// token (the DID of the kid, see tokenHeader), the same issuer as the status
// list credential, so a relying party can resolve the signing key from the
// issuer. A list stored without a DID keeps its origin as iss.
func tokenClaims(statusList, did, origin string, bits, listID int, now time.Time) map[string]any {
	issuer := did
	if issuer == "" {
		issuer = origin
	}

	return map[string]any{
		"status_list": map[string]any{
			"bits": bits,
			"lst":  statusList,
		},
		"iss": issuer,
		"sub": fmt.Sprintf("%s/%d", strings.TrimRight(origin, "/"), listID),
		"iat": now.Unix(),
		"exp": now.AddDate(1, 0, 0).Unix(),
	}
}

// tokenHeader builds the JOSE header of a Status List Token: the signing key
// is named by the DID and the key name.
func tokenHeader(did, key string) map[string]any {
	return map[string]any{
		"kid": did + "#" + key,
		"typ": "statuslist+jwt",
	}
}

func RequestTokenSigning(
	tenantID string,
	groupid string,
	statusList string,
	key string,
	namespace string,
	group string,
	did string,
	origin string,
	bits int,
	listID int,
) ([]byte, error) {

	client, err := cloudeventprovider.New(
		cloudeventprovider.Config{
			Protocol: cloudeventprovider.ProtocolTypeNats,
			Settings: cloudeventprovider.NatsConfig{
				Url:          config.CurrentStatusListConfig.Nats.Url,
				QueueGroup:   config.CurrentStatusListConfig.Nats.QueueGroup,
				TimeoutInSec: config.CurrentStatusListConfig.Nats.TimeoutInSec,
			},
		},
		cloudeventprovider.Req,
		config.CurrentStatusListConfig.SignerTopic,
	)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	payload := tokenStatusClaims(did, origin, statusList, bits, listID, time.Now())

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	header := tokenHeader(did, key)

	headerBytes, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}

	req := messaging.CreateTokenRequest{
		Request: common.Request{
			TenantId:  tenantID,
			GroupId:   groupid,
			RequestId: uuid.NewString(),
		},
		Namespace: namespace,
		Group:     group,
		Key:       key,
		Payload:   payloadBytes,
		Header:    headerBytes,
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	ev, err := cloudeventprovider.NewEvent(
		"statuslist-service",
		messaging.SignerServiceSignTokenType,
		body,
	)
	if err != nil {
		return nil, err
	}

	reply, err := client.RequestCtx(context.Background(), ev)
	if err != nil {
		return nil, err
	}

	var tokenReply messaging.CreateTokenReply
	if err := json.Unmarshal(reply.Data(), &tokenReply); err != nil {
		return nil, err
	}

	if tokenReply.Error != nil {
		return nil, errors.New(tokenReply.Error.Msg)
	}

	return tokenReply.Token, nil
}

// tokenStatusClaims uses the issuer identity rather than the list's HTTP origin.
func tokenStatusClaims(did, origin, statusList string, bits, listID int, now time.Time) map[string]any {
	return map[string]any{
		"status_list": map[string]any{
			"bits": bits,
			"lst":  statusList,
		},
		"iss": did,
		"sub": fmt.Sprintf("%s/%d", strings.TrimRight(origin, "/"), listID),
		"iat": now.Unix(),
		"exp": now.AddDate(1, 0, 0).Unix(),
	}
}
