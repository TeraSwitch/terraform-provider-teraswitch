package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/TeraSwitch/terraform-provider/client"
)

// The API reads the power command from a JSON body ({"command":"PowerOff"}) and
// answers 415 Unsupported Media Type when it arrives as a query parameter.
func TestPowerCommand_IsSentAsJSONBody(t *testing.T) {
	type call func(c *client.ClientWithResponses, cmd client.PowerCommand) (int, error)

	tests := []struct {
		name string
		path string
		send call
	}{
		{
			name: "metal",
			path: "/v2/Metal/101/PowerCommand",
			send: func(c *client.ClientWithResponses, cmd client.PowerCommand) (int, error) {
				res, err := c.PostV2MetalIdPowerCommandWithResponse(context.Background(), 101,
					client.PowerCommandRequest{Command: cmd})
				if err != nil {
					return 0, err
				}
				return res.StatusCode(), nil
			},
		},
		{
			name: "cloud compute",
			path: "/v2/Instance/101/PowerCommand",
			send: func(c *client.ClientWithResponses, cmd client.PowerCommand) (int, error) {
				res, err := c.PostV2InstanceIdPowerCommandWithResponse(context.Background(), 101,
					client.PowerCommandRequest{Command: cmd})
				if err != nil {
					return 0, err
				}
				return res.StatusCode(), nil
			},
		},
	}

	for _, tt := range tests {
		for _, cmd := range []client.PowerCommand{client.PowerOff, client.PowerOn} {
			t.Run(tt.name+"/"+string(cmd), func(t *testing.T) {
				var got *http.Request
				var gotBody []byte
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					got = r
					gotBody, _ = io.ReadAll(r.Body)
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"success":true}`))
				}))
				defer srv.Close()

				c, err := client.NewClientWithResponses(srv.URL)
				require.NoError(t, err)

				status, err := tt.send(c, cmd)
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, status)

				require.Equal(t, http.MethodPost, got.Method)
				require.Equal(t, tt.path, got.URL.Path)
				require.Empty(t, got.URL.RawQuery)
				require.Equal(t, "application/json", got.Header.Get("Content-Type"))
				require.JSONEq(t, `{"command":"`+string(cmd)+`"}`, string(gotBody))
			})
		}
	}
}
