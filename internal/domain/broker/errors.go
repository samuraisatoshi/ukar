package broker

import "errors"

var (
	ErrInvalidTopicName      = errors.New("broker: topic name cannot be empty")
	ErrPayloadTooLarge       = errors.New("broker: payload exceeds MaxPayloadBytes limit")
	ErrInvalidSeq            = errors.New("broker: sequence number must be > 0")
	ErrInvalidSubscriberRole = errors.New("broker: unknown subscriber role")
	ErrTopicAlreadyInactive  = errors.New("broker: topic is already inactive")
	ErrTopicNotActive        = errors.New("broker: topic is not active")
	ErrOffsetNotAdvanced     = errors.New("broker: seq does not advance current offset")
	ErrEmptyID               = errors.New("broker: ID cannot be empty")
	ErrEmptyReason           = errors.New("broker: dead-letter reason cannot be empty")
)
