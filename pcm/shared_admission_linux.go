//go:build linux

package pcm

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	alsa "github.com/sparques/go-alsa"
)

type sharedPeerAuthenticator func(int, sharedPeerPolicy) (sharedPeerCredentials, error)

type sharedBrokerAdmission struct {
	mode         sharedMode
	direction    alsa.Stream
	generation   uint64
	parameters   sharedStreamParameters
	policy       sharedPeerPolicy
	authenticate sharedPeerAuthenticator
	claims       *sharedChannelClaims
	nextClient   atomic.Uint64
}

func newSharedBrokerAdmission(mode sharedMode, direction alsa.Stream, generation uint64, parameters sharedStreamParameters, policy sharedPeerPolicy) (*sharedBrokerAdmission, error) {
	header := sharedMessageHeader{Operation: sharedOperationHello, Mode: mode, Direction: direction}
	if err := header.validate(); err != nil {
		return nil, err
	}
	if generation == 0 {
		return nil, fmt.Errorf("alsa pcm: shared broker generation is zero")
	}
	validation := parameters
	validation.FirstChannel, validation.ChannelCount = 0, 0
	if mode == sharedModeShare {
		validation.ChannelCount = validation.Channels
	}
	if err := validation.validate(mode); err != nil {
		return nil, err
	}
	parameters.FirstChannel, parameters.ChannelCount = 0, 0
	admission := &sharedBrokerAdmission{
		mode: mode, direction: direction, generation: generation, parameters: parameters,
		policy: policy, authenticate: authenticateSharedPeer,
	}
	if mode == sharedModeShare {
		claims, err := newSharedChannelClaims(int(parameters.Channels))
		if err != nil {
			return nil, err
		}
		admission.claims = claims
	}
	return admission, nil
}

type sharedBrokerClient struct {
	ID          uint64
	Credentials sharedPeerCredentials
	Parameters  sharedStreamParameters
	Descriptors *sharedRingDescriptors
	claims      *sharedChannelClaims
	closeOnce   sync.Once
	closeErr    error
}

func (c *sharedBrokerClient) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.claims != nil {
			c.claims.release(c.ID)
		}
		if c.Descriptors != nil {
			c.closeErr = c.Descriptors.Close()
			c.Descriptors = nil
		}
	})
	return c.closeErr
}

func (a *sharedBrokerAdmission) admit(socket int) (client *sharedBrokerClient, err error) {
	if a == nil || a.authenticate == nil || a.generation == 0 {
		return nil, fmt.Errorf("alsa pcm: uninitialized shared broker admission")
	}
	credentials, err := a.authenticate(socket, a.policy)
	if err != nil {
		return nil, err
	}
	message, err := receiveSharedMessage(socket)
	if err != nil {
		return nil, err
	}
	defer closeSharedDescriptors(message.Descriptors)
	requested, err := validateSharedHello(message)
	if err != nil {
		return nil, err
	}
	if message.Header.Mode != a.mode || message.Header.Direction != a.direction {
		return nil, fmt.Errorf("alsa pcm: shared hello mode or direction differs from broker")
	}
	if !compatibleSharedParameters(requested, a.parameters) {
		return nil, fmt.Errorf("alsa pcm: shared hello parameters differ from broker")
	}
	clientID := a.nextClient.Add(1)
	if clientID == 0 {
		return nil, fmt.Errorf("alsa pcm: shared client id space exhausted")
	}
	claimed := false
	if a.mode == sharedModeShare {
		if err := a.claims.claim(clientID, int(requested.FirstChannel), int(requested.ChannelCount)); err != nil {
			return nil, err
		}
		claimed = true
	}
	defer func() {
		if err != nil && claimed {
			a.claims.release(clientID)
		}
	}()

	descriptors, err := createSharedRingDescriptors(a.direction, int(a.parameters.Channels), a.parameters.Capacity, a.generation)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, descriptors.Close())
		}
	}()
	response := a.parameters
	if a.mode == sharedModeShare {
		response.FirstChannel, response.ChannelCount = requested.FirstChannel, requested.ChannelCount
	}
	payload, err := response.marshal(a.mode)
	if err != nil {
		return nil, err
	}
	numbers, err := descriptors.descriptorNumbers()
	if err != nil {
		return nil, err
	}
	header := sharedMessageHeader{
		Operation: sharedOperationAccept, Mode: a.mode, Direction: a.direction,
		PayloadSize: uint32(len(payload)), Generation: a.generation, ClientID: clientID, Descriptors: 3,
	}
	if err := sendSharedMessage(socket, header, payload, numbers[:]); err != nil {
		return nil, err
	}
	return &sharedBrokerClient{
		ID: clientID, Credentials: credentials, Parameters: response,
		Descriptors: descriptors, claims: a.claims,
	}, nil
}

// disconnect receives and validates one client's terminal message. The client
// is closed and its channel claims are released on every return path, including
// malformed messages and abrupt peer loss.
func (a *sharedBrokerAdmission) disconnect(socket int, client *sharedBrokerClient) (err error) {
	if a == nil || client == nil {
		return fmt.Errorf("alsa pcm: invalid shared broker disconnect")
	}
	defer func() { err = errors.Join(err, client.Close()) }()
	message, err := receiveSharedMessage(socket)
	if err != nil {
		return err
	}
	defer closeSharedDescriptors(message.Descriptors)
	if message.Header.Mode != a.mode || message.Header.Direction != a.direction {
		return fmt.Errorf("alsa pcm: shared disconnect mode or direction differs from broker")
	}
	return validateSharedTerminal(message, sharedOperationDisconnect, a.generation, client.ID)
}

func compatibleSharedParameters(requested, configured sharedStreamParameters) bool {
	return requested.Rate == configured.Rate && requested.Channels == configured.Channels &&
		requested.PeriodFrames == configured.PeriodFrames && requested.Capacity == configured.Capacity
}
