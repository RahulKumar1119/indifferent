package welcome

import "github.com/rahul/indifferent/backend/internal/campaign/emaillayout"

// The words of the five emails. Every claim here is about something the
// product does today; links go to pages that exist (the tests check each one
// against the frontend's routes and articles).

type item = emaillayout.Item

type email struct {
	step      string
	Subject   string
	Preheader string
	Heading   string
	Intro     []string
	Items     []item
	Outro     []string
	CTALabel  string
	CTAURL    string
}

func emails(base string) []email {
	return []email{
		{
			step:      "day-0",
			Subject:   "Welcome to Indifferent",
			Preheader: "Your first video is a few minutes away.",
			Heading:   "Welcome to Indifferent",
			Intro: []string{
				"Thanks for signing up. Indifferent turns text, stories and long recordings into videos ready for YouTube, Shorts and Reels.",
				"The quickest way to start is to pick what you already have: a recording, a story or a quiz. We take it from there.",
			},
			CTALabel: "Make your first video",
			CTAURL:   base + "/new",
			Outro: []string{
				"Over the next two weeks we will send you four short emails with tips. You can stop them at any time with the link below.",
			},
		},
		{
			step:      "day-1",
			Subject:   "Make your first Short or story video",
			Preheader: "Two ways to start, and what each one needs.",
			Heading:   "Two ways to make your first video",
			Intro:     []string{"Both run on our servers, so you can close the tab while they work. Your finished videos stay in your account."},
			Items: []item{
				{
					Title: "AI Shorts, from a long video",
					Text:  "Upload a video or audio file of 30 seconds to 1 hour. You get up to three ranked vertical clips with burned-in captions and framing that follows the speaker.",
					URL:   base + "/shorts", Link: "Upload a recording",
				},
				{
					Title: "Story to video, from a few paragraphs",
					Text:  "Paste a short story. A model plans the scenes, you choose a stock photo or clip for each one, and the narration is spoken in the story's own language.",
					URL:   base + "/story", Link: "Write a story",
				},
			},
			CTALabel: "Open the studio",
			CTAURL:   base + "/new",
		},
		{
			step:      "day-3",
			Subject:   "More tools in your Indifferent account",
			Preheader: "Quiz videos, merging clips, infographics and watermarks.",
			Heading:   "More than Shorts",
			Intro:     []string{"Your account comes with these as well. The last three run entirely in your browser: nothing you put in them is uploaded."},
			Items: []item{
				{
					Title: "Quiz videos",
					Text:  "Upload a TXT file of multiple-choice questions and get a narrated 1920×1080 video with answer reveals.",
					URL:   base + "/features/txt-to-video-quiz/", Link: "How quiz videos work",
				},
				{
					Title: "Merge videos",
					Text:  "Join up to 20 videos and photos into one MP4, in any order and any shape, with an optional crossfade and music.",
					URL:   base + "/tools/merge-video/", Link: "Merge videos",
				},
				{
					Title: "Infographic maker",
					Text:  "20 templates for key points, steps, timelines and charts from your own numbers. Download a PNG, JPG or PDF.",
					URL:   base + "/tools/infographic-maker/", Link: "Make an infographic",
				},
				{
					Title: "Watermark tool",
					Text:  "Put your logo or name on an image before you share it.",
					URL:   base + "/tools/add-watermark/", Link: "Add a watermark",
				},
			},
			CTALabel: "See every tool",
			CTAURL:   base + "/tools/",
		},
		{
			step:      "day-7",
			Subject:   "Four things that make a Short worth watching",
			Preheader: "Hooks, captions, thumbnails and the last second.",
			Heading:   "Four things that make a Short worth watching",
			Items: []item{
				{
					Title: "Open with the point",
					Text:  "Say what the viewer gets in the first two seconds. A story plan starts with a hook line; keep it short and specific, and cut anything before it.",
					URL:   base + "/features/story-video/", Link: "Story to video",
				},
				{
					Title: "Keep the captions on",
					Text:  "Many people watch with the sound off. Large captions in the middle of the frame, a few words at a time, are easier to follow than full sentences.",
					URL:   base + "/blog/animated-captions-for-shorts/", Link: "Animated captions for Shorts",
				},
				{
					Title: "Choose the thumbnail on purpose",
					Text:  "A clear face and three words or fewer usually read best at phone size. AI Shorts can draw three thumbnail ideas from your own footage.",
					URL:   base + "/features/ai-shorts/", Link: "AI Shorts",
				},
				{
					Title: "Give people a reason to reply",
					Text:  "End on a question or a strong last line instead of a fade out. Effects help when they are rare: a zoom on the key moment beats one on every cut.",
					URL:   base + "/blog/video-effects-for-shorts/", Link: "Video effects for Shorts",
				},
			},
			CTALabel: "Make a Short",
			CTAURL:   base + "/shorts",
		},
		{
			step:      "day-14",
			Subject:   "What's new at Indifferent, and a question for you",
			Preheader: "Recent changes, and what you would change next.",
			Heading:   "What's new, and a question",
			Intro:     []string{"A few things we added recently:"},
			Items: []item{
				{
					Title: "Voice previews",
					Text:  "Hear how a scene of your story sounds before you make the whole video.",
					URL:   base + "/story", Link: "Your stories",
				},
				{
					Title: "Post copy",
					Text:  "Ask for a title, captions and hashtags for YouTube, TikTok and Instagram Reels, written from the words of your clip or story.",
					URL:   base + "/shorts/history", Link: "Your Shorts",
				},
				{
					Title: "Merge videos",
					Text:  "Join clips and photos into one MP4 in your browser, without uploading them.",
					URL:   base + "/tools/merge-video/", Link: "Merge videos",
				},
			},
			Outro: []string{
				"And the question: what would make Indifferent more useful to you? Reply to this email. It goes to the person who builds the product, and every reply is read.",
			},
			CTALabel: "See everything that is new",
			CTAURL:   base + "/whats-new",
		},
	}
}
