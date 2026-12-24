package broker

import "errors"

var (
	ErrTopicNotFound    = errors.New("broker: topic not found")
	ErrBrokerNotRunning = errors.New("broker: engine is not running")
	ErrPublishTimeout   = errors.New("broker: publish timed out — buffer full")
	ErrTopicExists      = errors.New("broker: topic already registered")
)
