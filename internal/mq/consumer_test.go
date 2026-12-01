package mq

import (
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestRetryOf(t *testing.T) {
	tests := []struct {
		name    string
		headers amqp.Table
		want    int
	}{
		{name: "nil headers", headers: nil, want: 0},
		{name: "missing key", headers: amqp.Table{}, want: 0},
		{name: "int", headers: amqp.Table{headerRetry: 2}, want: 2},
		{name: "int32", headers: amqp.Table{headerRetry: int32(3)}, want: 3},
		{name: "int64", headers: amqp.Table{headerRetry: int64(4)}, want: 4},
		{name: "uint8", headers: amqp.Table{headerRetry: uint8(5)}, want: 5},
		{name: "uint32", headers: amqp.Table{headerRetry: uint32(6)}, want: 6},
		{name: "unknown type", headers: amqp.Table{headerRetry: "7"}, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := retryOf(tt.headers); got != tt.want {
				t.Fatalf("retryOf = %d, want %d", got, tt.want)
			}
		})
	}
}
