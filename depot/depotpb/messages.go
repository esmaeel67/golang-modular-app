package depotpb

import (
	"github.com/esmaeel67/golang-modular-app/internal/registry"
	"github.com/esmaeel67/golang-modular-app/internal/registry/serdes"
)

const (
	ShoppingListAggregateChannel = "mallbots.depot.event.ShoppingList"
	ShoppingListCompletedEvent   = "depotapi.ShoppingListCompleted"

	CommandChannel = "mallbots.depot.commands"

	CreateShoppingListCommand = "depotapi.CreateShoppingListCommand"
	CancelShoppingListCommand = "depotapi.CancelShoppingListCommand"
	InitiateShoppingCommand   = "depotapi.InitiateShoppingCommand"

	CreatedShoppingListReply = "depotapi.CreatedShoppingListReply"
)

func Registrations(reg registry.Registry) (err error) {
	serde := serdes.NewProtoSerde(reg)

	if err = serde.Register(&ShoppingListCompleted{}); err != nil {
		return err
	}
	if err = serde.Register(&CreateShoppingList{}); err != nil {
		return err
	}

	if err = serde.Register(&CancelShoppingList{}); err != nil {
		return err
	}
	if err = serde.Register(&InitiateShopping{}); err != nil {
		return err
	}

	if err = serde.Register(&CreatedShoppingList{}); err != nil {
		return err
	}
	return
}

// Events
func (*ShoppingListCompleted) Key() string {
	return ShoppingListCompletedEvent
}

// func (*Shop)
// commands
func (*CreateShoppingList) Key() string {
	return CreateShoppingListCommand
}
func (*CancelShoppingList) Key() string {
	return CancelShoppingListCommand
}
func (*InitiateShopping) Key() string {
	return InitiateShoppingCommand
}

// Replies
func (*CreatedShoppingList) Key() string {
	return CreatedShoppingListReply
}
