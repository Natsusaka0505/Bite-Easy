// Package linebot 封裝 LINE Messaging API SDK。
// 對上層暴露簡單的 Reply / Push 方法，並集中處理簽名驗證。
package linebot

import (
	"fmt"
	"net/http"

	"github.com/line/line-bot-sdk-go/v7/linebot"
)

// Client 持有底層 SDK client，供 handler 使用。
type Client struct {
	bot *linebot.Client
}

func New(channelSecret, channelToken string) (*Client, error) {
	bot, err := linebot.New(channelSecret, channelToken)
	if err != nil {
		return nil, fmt.Errorf("init line bot: %w", err)
	}
	return &Client{bot: bot}, nil
}

// ParseRequest 驗證簽名並解析 LINE 傳來的 events。
// 簽名驗證由 SDK 內部處理（HMAC-SHA256 + ChannelSecret）。
func (c *Client) ParseRequest(r *http.Request) ([]*linebot.Event, error) {
	return c.bot.ParseRequest(r)
}

// ReplyText 用 reply token 回傳純文字。
// reply token 在每個 event 上只能用一次，收到 event 後要在 1 分鐘內使用。
func (c *Client) ReplyText(replyToken, text string) error {
	_, err := c.bot.ReplyMessage(replyToken, linebot.NewTextMessage(text)).Do()
	return err
}

// ReplyFlex 回傳 Flex Message（例如餐廳卡片 carousel）。
// altText 是不支援 Flex 的環境（例如舊版通知）顯示的替代文字。
func (c *Client) ReplyFlex(replyToken, altText string, contents linebot.FlexContainer) error {
	_, err := c.bot.ReplyMessage(replyToken, linebot.NewFlexMessage(altText, contents)).Do()
	return err
}

// PushText 主動推播給特定 user/group/room。用於非回應的場景
// （例如用餐結束後的評分提醒）。注意：push 計入 LINE 免費額度。
func (c *Client) PushText(to, text string) error {
	_, err := c.bot.PushMessage(to, linebot.NewTextMessage(text)).Do()
	return err
}
