package linebot

import (
	"fmt"

	"biteeasy/internal/places"

	"github.com/line/line-bot-sdk-go/v7/linebot"
)

// BuildRestaurantCarousel 把多間餐廳組成 Flex Carousel。
//
// reasons[i] 是對應 restaurants[i] 的推薦理由（可為空，Week 2 接 Groq 後填入）。
// photoURLFn 負責把 Restaurant.PhotoName 轉成可直接載入的 URL。
//
// LINE 限制：Carousel 最多 12 張 bubble；這裡限制 10 張以保留彈性。
func BuildRestaurantCarousel(
	restaurants []places.Restaurant,
	reasons []string,
	photoURLFn func(photoName string) string,
) *linebot.CarouselContainer {
	const maxCards = 10
	if len(restaurants) > maxCards {
		restaurants = restaurants[:maxCards]
	}

	bubbles := make([]*linebot.BubbleContainer, 0, len(restaurants))
	for i, r := range restaurants {
		reason := ""
		if i < len(reasons) {
			reason = reasons[i]
		}
		bubbles = append(bubbles, buildRestaurantBubble(r, reason, photoURLFn))
	}
	return &linebot.CarouselContainer{
		Type:     linebot.FlexContainerTypeCarousel,
		Contents: bubbles,
	}
}

func buildRestaurantBubble(
	r places.Restaurant,
	reason string,
	photoURLFn func(photoName string) string,
) *linebot.BubbleContainer {
	// Header image（Place photo）
	var hero *linebot.ImageComponent
	if photoURL := photoURLFn(r.PhotoName); photoURL != "" {
		hero = &linebot.ImageComponent{
			Type:        linebot.FlexComponentTypeImage,
			URL:         photoURL,
			Size:        linebot.FlexImageSizeTypeFull,
			AspectRatio: linebot.FlexImageAspectRatioType20to13,
			AspectMode:  linebot.FlexImageAspectModeTypeCover,
		}
	}

	// meta 文字：⭐ 4.5 · 350m · $$
	meta := fmt.Sprintf("⭐ %.1f · %s · %s",
		r.Rating,
		formatDistance(r.DistanceMeters),
		formatPriceLevel(r.PriceLevel),
	)

	bodyContents := []linebot.FlexComponent{
		&linebot.TextComponent{
			Type:   linebot.FlexComponentTypeText,
			Text:   r.Name,
			Weight: linebot.FlexTextWeightTypeBold,
			Size:   linebot.FlexTextSizeTypeXl,
			Wrap:   true,
		},
		&linebot.TextComponent{
			Type:  linebot.FlexComponentTypeText,
			Text:  meta,
			Size:  linebot.FlexTextSizeTypeSm,
			Color: "#888888",
		},
	}

	if reason != "" {
		bodyContents = append(bodyContents, &linebot.TextComponent{
			Type:   linebot.FlexComponentTypeText,
			Text:   "💬 " + reason,
			Size:   linebot.FlexTextSizeTypeSm,
			Color: "#333333",
			Wrap:   true,
			Margin: linebot.FlexComponentMarginTypeMd,
		})
	}

	bubble := &linebot.BubbleContainer{
		Type: linebot.FlexContainerTypeBubble,
		Size: linebot.FlexBubbleSizeTypeKilo,
		Body: &linebot.BoxComponent{
			Type:     linebot.FlexComponentTypeBox,
			Layout:   linebot.FlexBoxLayoutTypeVertical,
			Spacing:  linebot.FlexComponentSpacingTypeSm,
			Contents: bodyContents,
		},
		Footer: &linebot.BoxComponent{
			Type:    linebot.FlexComponentTypeBox,
			Layout:  linebot.FlexBoxLayoutTypeVertical,
			Spacing: linebot.FlexComponentSpacingTypeSm,
			Contents: []linebot.FlexComponent{
				&linebot.ButtonComponent{
					Type:  linebot.FlexComponentTypeButton,
					Style: linebot.FlexButtonStyleTypePrimary,
					Action: &linebot.URIAction{
						Label: "📍 導航",
						URI:   fmt.Sprintf("https://www.google.com/maps/search/?api=1&query=%f,%f&query_place_id=%s", r.Lat, r.Lng, r.ID),
					},
				},
				&linebot.ButtonComponent{
					Type: linebot.FlexComponentTypeButton,
					Action: &linebot.PostbackAction{
						Label: "❤️ 想去",
						Data:  "action=save&rid=" + r.ID,
					},
				},
				&linebot.ButtonComponent{
					Type: linebot.FlexComponentTypeButton,
					Action: &linebot.PostbackAction{
						Label: "🔄 換一批",
						Data:  "action=refresh",
					},
				},
			},
		},
	}
	if hero != nil {
		bubble.Hero = hero
	}
	return bubble
}

func formatDistance(m float64) string {
	if m < 1000 {
		return fmt.Sprintf("%.0fm", m)
	}
	return fmt.Sprintf("%.1fkm", m/1000)
}

func formatPriceLevel(level int) string {
	switch level {
	case 1:
		return "$"
	case 2:
		return "$$"
	case 3:
		return "$$$"
	case 4:
		return "$$$$"
	default:
		return "—"
	}
}
