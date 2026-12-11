package client

import (
	"context"
	"fmt"
)

// Object is an event or a category as the API sends it: numbers are json.Number.
type Object = map[string]any

// GetEvent fetches an event by ID.
func (c *Client) GetEvent(ctx context.Context, id string) (Object, error) {
	var resp struct {
		Event Object `json:"event"`
	}
	if err := c.Call(ctx, "get_event", Object{"id": id}, &resp); err != nil {
		return nil, err
	}
	if resp.Event == nil {
		return nil, fmt.Errorf("get_event: the response has no event")
	}
	return resp.Event, nil
}

// CreateEvent creates an event and returns its ID.
func (c *Client) CreateEvent(ctx context.Context, event Object) (string, error) {
	var resp struct {
		ID string `json:"id"`
	}
	if err := c.Call(ctx, "create_event", event, &resp); err != nil {
		return "", err
	}
	return resp.ID, nil
}

// UpdateEvent replaces the properties of the event that event (with its id) holds and keeps the others.
func (c *Client) UpdateEvent(ctx context.Context, event Object) error {
	return c.Call(ctx, "update_event", event, nil)
}

// DeleteEvent deletes an event by ID.
func (c *Client) DeleteEvent(ctx context.Context, id string) error {
	return c.Call(ctx, "delete_event", Object{"id": id}, nil)
}

// GetCategory fetches a category by ID. Cronice lists categories only as a whole, so it reads the list.
func (c *Client) GetCategory(ctx context.Context, id string) (Object, error) {
	var resp struct {
		Rows []Object `json:"rows"`
	}
	// A limit of 0 returns the whole list.
	if err := c.Call(ctx, "get_categories", Object{"offset": 0, "limit": 0}, &resp); err != nil {
		return nil, err
	}
	for _, row := range resp.Rows {
		if row["id"] == id {
			return row, nil
		}
	}
	return nil, &APIError{Call: "get_categories", Code: "category", Description: "Failed to locate category: " + id}
}

// CreateCategory creates a category and returns its ID.
func (c *Client) CreateCategory(ctx context.Context, category Object) (string, error) {
	var resp struct {
		ID string `json:"id"`
	}
	if err := c.Call(ctx, "create_category", category, &resp); err != nil {
		return "", err
	}
	return resp.ID, nil
}

// UpdateCategory replaces the properties of the category that category (with its id) holds.
func (c *Client) UpdateCategory(ctx context.Context, category Object) error {
	return c.Call(ctx, "update_category", category, nil)
}

// DeleteCategory deletes a category by ID.
func (c *Client) DeleteCategory(ctx context.Context, id string) error {
	return c.Call(ctx, "delete_category", Object{"id": id}, nil)
}
