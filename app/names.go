package main

import (
	"math/rand/v2"
	"strings"
)

/* The name generator. It works offline by joining parts, so it never runs out. */

var nameParts = map[string][]string{
	"zhS":  strings.Fields(`Li Wang Zhang Liu Chen Yang Zhao Huang Zhou Wu Xu Sun Hu Zhu Gao Lin He Guo Ma Luo Liang Song Zheng Xie Han Tang Feng Yu Dong Xiao Cheng Cao Yuan Deng Fu Shen Peng Lu Su Jiang Cai Jia Ding Wei Xue Ye Yan Pan Du Dai Xia Zhong Tian Ren Fan Fang Shi Yao Tan Liao Zou Xiong Jin Hao Kong Bai Cui Kang Mao Qiu Qin Gu Hou Shao Meng Long Wan Duan Qian Yin Yi Mo Nangong Murong Shangguan Ouyang Zhuge Sima`),
	"zhM":  strings.Fields(`feng chen hao tian long yun xuan ming jian lei yang wei jun han yi zhan ye kai rui bo ze lin xiu shan hai chang qing mo yuan heng cheng`),
	"zhF":  strings.Fields(`yue lan xue ling mei yao rou qing yan xin ying shu wan ning zhi hua yun lian xi yu yi shuang rui xia qiu jing die fei su an`),
	"jpS":  strings.Fields(`Sato Takahashi Tanaka Watanabe Ito Yamamoto Nakamura Kobayashi Kato Yoshida Yamada Sasaki Matsumoto Inoue Kimura Shimizu Hayashi Saito Mori Abe Ikeda Hashimoto Ishikawa Ogawa Okada Hasegawa Fujita Goto Kondo Murakami Aoki Fujiwara Kurosawa Hoshino Tachibana Shirogane Kuroda Minamoto Asahina Kisaragi Mizuno Amano Takamine`),
	"jpM":  strings.Fields(`Haruto Ren Sota Yuto Kaito Riku Hinata Takumi Yuma Daichi Kenji Akira Hiroshi Shinji Ryo Kazuki Tatsuya Satoshi Naoki Makoto Souma Itsuki Hayate Shun Toru Jin Rei Kaede Tsubasa Asahi`),
	"jpF":  strings.Fields(`Yui Hina Sakura Aoi Rin Mio Yuna Haruka Akari Misaki Nanami Kaori Ayaka Emi Yuki Chihiro Mai Asuka Natsuki Shiori Hotaru Kotone Sayuri Tsukiko Hikari Izumi Ritsu Chiyo Suzu Miyuki`),
	"krS":  strings.Fields(`Kim Lee Park Choi Jung Kang Cho Yoon Jang Lim Han Oh Seo Shin Kwon Hwang Ahn Song Hong Yoo Ko Moon Yang Son Bae Baek Nam Shim Noh Ha Joo Min Cha Goo Do`),
	"krM":  strings.Fields(`Min-jun Seo-jun Do-yoon Ji-ho Jun-seo Ha-joon Hyun-woo Jin-woo Sung-min Tae-yang Dong-hyun Woo-jin Seung-ho Jae-hyun Kang-min Yi-jun Si-woo Geon-woo Ye-jun Joon-ho Tae-oh Hae-seong Ki-young Moo-young`),
	"krF":  strings.Fields(`Seo-yeon Ji-woo Ha-eun Min-seo Soo-ah Ji-yoo Chae-won Da-eun Ye-eun Yoo-jin Hye-jin Eun-ji Soo-bin Na-yeon Ji-min Ha-rin Seol-ah Bo-ra Yeon-hee Mi-rae Ah-reum Se-ah Hae-won Yi-seul`),
	"inS":  strings.Fields(`Sharma Verma Singh Patel Gupta Kumar Reddy Iyer Nair Menon Rao Joshi Mehta Desai Kapoor Malhotra Chauhan Rathore Thakur Mishra Tiwari Banerjee Mukherjee Chatterjee Das Bose Sen Pillai Naidu Gowda Kulkarni Deshmukh Shekhawat Khan Ansari Siddiqui Gill Sandhu`),
	"inM":  strings.Fields(`Aarav Vihaan Arjun Rohan Kabir Aditya Karan Vikram Rudra Ishaan Dev Aryan Raghav Siddharth Harsh Nikhil Manav Yash Veer Samar Dhruv Abhimanyu Tejas Omkar Zain Farhan Imran Gurpreet Neel Pranav`),
	"inF":  strings.Fields(`Ananya Diya Isha Kavya Meera Priya Riya Sanya Tara Aditi Nisha Pooja Shreya Anika Naina Radhika Ira Myra Avni Gauri Lakshmi Vidya Zoya Sara Aisha Simran Tanvi Mrinal Charu Leela`),
	"enS":  strings.Fields(`Ashford Blackwood Carter Davenport Ellis Fairchild Grey Hawthorne Irving Kingsley Langley Marlowe Norwood Prescott Quinn Radcliffe Sinclair Thorne Underhill Vance Whitlock Yardley Mercer Holloway Calloway Winslow Barrow Finch Hale Lockhart Sutton Drake Voss Harper Cole Reed Ward Brooks Hayes Pike`),
	"enM":  strings.Fields(`James Henry Oliver Edmund Theodore Arthur Silas Julian Felix Gideon Nathaniel Ezra Caleb Marcus Adrian Dorian Rowan Elias Jasper Miles Lucas Owen Simon Hugo Victor Leon Tobias Reuben Conrad Desmond`),
	"enF":  strings.Fields(`Eleanor Clara Amelia Rosalind Vivian Iris Violet Hazel Beatrice Cordelia Margaret Evelyn Audrey Josephine Lydia Miriam Nora Ophelia Sylvia Tessa Willa Adelaide Freya Imogen Juliet Mabel Rowena Sabrina Celeste Edith`),
	"fa":   strings.Fields(`ael bel cal dar el fen gal hel is jar kal lor mar nor or per quil ral ser tal ul val wren xan yr zeph thal bry cor drae syl vey ash tor kael`),
	"fm":   strings.Fields(`a e i o u ae ia an en ar or il al eth in`),
	"feM":  strings.Fields(`dor rin ric thas mir gorn ron dan vik rak nar rik dris mund gar las tan vor`),
	"feF":  strings.Fields(`ra na lia wen riel lith sa nia mira dra ssa thea lyn ria nelle vina this`),
	"plA":  strings.Fields(`Ash Black Bright Cold Crow Dawn Deep Dusk Ember Frost Gold Grey High Hollow Iron Lost Moon Oak Raven Red River Salt Shadow Silver Star Stone Storm Sun Thorn White Winter Wolf`),
	"plB":  strings.Fields(`bridge brook burg cliff crest dale fall fell field ford gate glen grove harbor haven helm hold hollow keep mere moor mouth peak point reach rest ridge shore spire vale wick wood`),
	"elA":  {"Azure", "Crimson", "Jade", "Golden", "Silent", "Nine Heavens", "Frozen", "Violet", "Hidden", "Eternal", "Fallen", "Burning", "White Crane", "Black Tortoise", "Moonlit", "Thousand Leaf", "Drifting", "Broken", "Ancient", "Starlit", "Iron", "Blood", "Clear Water", "Heaven's"},
	"elB":  {"Cloud", "Lotus", "Sword", "Dragon", "Phoenix", "Mountain", "River", "Flame", "Thunder", "Moon", "Snow", "Spirit", "Pine", "Wind", "Star", "Tiger", "Shadow", "Orchid", "Sun", "Mist"},
	"secC": {"Sect", "Pavilion", "Palace", "Clan", "Hall", "Valley", "Academy", "Alliance", "Temple", "Order"},
	"skC":  {"Sword Art", "Fist", "Palm", "Step", "Breathing Method", "Scripture", "Slash", "Seal", "Body Technique", "Formation", "Finger", "Domain"},
	"itC":  {"Blade", "Spear", "Bow", "Ring", "Robe", "Pill", "Mirror", "Bell", "Lantern", "Cauldron", "Fan", "Crown", "Pearl", "Staff", "Gauntlet"},
}

func anyOf(k string) string { l := nameParts[k]; return l[rand.IntN(len(l))] }

func capital(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func half() bool { return rand.IntN(2) == 0 }

// by chooses the list for a sex: f, m, or any.
func by(sex, m, f string) string {
	if sex == "m" || sex != "f" && half() {
		return anyOf(m)
	}
	return anyOf(f)
}

type nameKind struct {
	name   string
	person bool
	make   func(sex string) string
}

func pairOf(c string) func(string) string {
	return func(string) string {
		a, b := anyOf("elA"), anyOf("elB")
		for strings.Contains(a, b) {
			b = anyOf("elB")
		}
		return a + " " + b + " " + anyOf(c)
	}
}

var nameKinds = []nameKind{
	{"Fantasy", true, func(s string) string {
		n := anyOf("fa")
		if rand.IntN(20) < 9 {
			n += anyOf("fm")
		}
		n = capital(n + by(s, "feM", "feF"))
		if half() {
			ends := []string{"bane", "born", "brand", "fall", "fire", "heart", "song", "stride", "ward", "weaver"}
			n += " " + anyOf("plA") + ends[rand.IntN(len(ends))]
		}
		return n
	}},
	{"Chinese", true, func(s string) string {
		l := "zhF"
		if s == "m" || s != "f" && half() {
			l = "zhM"
		}
		a, b := anyOf(l), ""
		if rand.IntN(100) >= 35 {
			// Two syllables that repeat a sound read badly.
			for b = anyOf(l); b == a; b = anyOf(l) {
			}
		}
		return anyOf("zhS") + " " + capital(a) + b
	}},
	{"Japanese", true, func(s string) string { return anyOf("jpS") + " " + by(s, "jpM", "jpF") }},
	{"Korean", true, func(s string) string { return anyOf("krS") + " " + by(s, "krM", "krF") }},
	{"Indian", true, func(s string) string { return by(s, "inM", "inF") + " " + anyOf("inS") }},
	{"English", true, func(s string) string { return by(s, "enM", "enF") + " " + anyOf("enS") }},
	{"Town or place", false, func(string) string { return anyOf("plA") + anyOf("plB") }},
	{"Sect or guild", false, pairOf("secC")},
	{"Skill or technique", false, pairOf("skC")},
	{"Weapon or item", false, pairOf("itC")},
}

func kindOf(name string) nameKind {
	for _, k := range nameKinds {
		if k.name == name {
			return k
		}
	}
	return nameKinds[0]
}

func makeNames(kind, sex string, n int) (out []string) {
	k, seen := kindOf(kind), map[string]bool{}
	for i := 0; len(out) < n && i < n*20; i++ {
		if x := k.make(sex); !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return
}
