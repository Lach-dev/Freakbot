package main

import (
	"FreakBob/commands"
	"FreakBob/config"
	"FreakBob/infractions"
	"FreakBob/util"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/bwmarrin/discordgo"
)

var botConfig *config.Config

const spongebobArt = "```        .--'''''''''--.\n     .'      .---.      '.\n    /    .-----------.    \\\n   /        .-----.        \\\n   |       .-.   .-.       |\n   |      /   \\ /   \\      |\n    \\    | .-. | .-. |    /\n     '-._| | | | | | |_.-'\n         | '-' | '-' |\n          \\___/ \\___/\n       _.-'  /   \\  `-._\n     .' _.--|     |--._ '.\n     ' _...-|     |-..._ '\n            |     |\n            '.___.'\n              | |\n             _| |_\n            /\\( )/\\\n           /  ` '  \\\n          | |     | |\n          '-'     '-'\n          | |     | |\n          | |     | |\n          | |-----| |\n       .`/  |     | |/`.\n       |    |     |    |\n       '._.'| .-. |'._.'\n             \\ | /\n             | | |\n             | | |\n             | | |\n            /| | |\\\n          .'_| | |_`.\n          `. | | | .'\n       .    /  |  \\    .\n      /o`.-'  / \\  `-.`o\\\n     /o  o\\ .'   `. /o  o\\\n     `.___.'       `.___.' ```"

func main() {
	// Load config file
	var err error
	botConfig, err = config.LoadConfig("config.json")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	dsn := infractions.BuildMySQLDSN(
		botConfig.DB.User,
		botConfig.DB.Password,
		botConfig.DB.Host,
		botConfig.DB.Port,
		botConfig.DB.Database,
	)

	// Initialize database
	if err := infractions.InitDB(dsn); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer func() {
		err := infractions.CloseDB()
		if err != nil {

		}
	}()

	token := botConfig.Discord.Token
	if token == "" {
		log.Fatal("DISCORD_BOT_TOKEN not set")
	}

	dg, err := discordgo.New("Bot " + token)
	if err != nil {
		log.Fatalf("error creating Discord session: %v", err)
	}

	dg.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsMessageContent | discordgo.IntentsGuilds | discordgo.IntentsGuildMembers

	// Add handler for interactions
	dg.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}

		switch i.ApplicationCommandData().Name {
		case "ping":
			err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: spongebobArt, // :p
				},
			})
			if err != nil {
				log.Printf("failed to respond to /ping: %v", err)
			}
		case "ban":
			commands.HandleBanCommand(s, i, botConfig)
		case "infractions":
			handleInfractionsCommand(s, i)
		case "warn":
			commands.HandleWarnCommand(s, i)
		case "unban":
			commands.HandleUnbanCommand(s, i, botConfig)
		case "mute":
			commands.HandleMuteCommand(s, i, botConfig)
		case "unmute":
			commands.HandleUnmuteCommand(s, i, botConfig)
		case "extend":
			commands.HandleExtendCommand(s, i)
		}
	})

	dg.AddHandler(func(s *discordgo.Session, m *discordgo.GuildMemberAdd) {
		// check user for active mute
		activeMute, err := infractions.GetActiveMute(m.User.ID)
		if err != nil {
			log.Printf("Failed to check active mute for user %s: %v", m.User.ID, err)
			return
		}

		if activeMute == nil {
			return
		}

		// check if server is in our list of servers
		isMutedInThisServer := false
		for _, serverID := range activeMute.ServerIDs {
			if serverID == m.GuildID {
				isMutedInThisServer = true
				break
			}
		}

		if !isMutedInThisServer {
			return
		}

		var mutedRoleID string
		for _, server := range botConfig.Servers {
			if server.GuildID == m.GuildID {
				mutedRoleID = server.MutedRoleID
				break
			}
		}

		if mutedRoleID == "" {
			log.Printf("No muted role configured for server %s", m.GuildID)
			return
		}

		// give role
		err = s.GuildMemberRoleAdd(m.GuildID, m.User.ID, mutedRoleID)
		if err != nil {
			log.Printf("Failed to pply muted role to user %s in server %s: %v", m.User.ID, m.GuildID, err)
		} else {
			log.Printf("Applied muted role to user %s in server %s", m.User.ID, m.GuildID)
		}
	})

	// Open websocket connection
	if err := dg.Open(); err != nil {
		log.Fatalf("error opening connection: %v", err)
	}
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		for range ticker.C {
			commands.CheckExpiredMutes(dg, botConfig)
		}
	}()
	defer func(dg *discordgo.Session) {
		err := dg.Close()
		if err != nil {

		}
	}(dg)

	// Register slash commands
	botCommands := []*discordgo.ApplicationCommand{
		{
			Name:        "ping",
			Description: "Find out",
		},
		{
			Name:        "ban",
			Description: "Ban a user from MBl network servers",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to ban",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "reason",
					Description: "Reason for the ban",
					Required:    false,
				},
			},
		},
		{
			Name:        "infractions",
			Description: "Look up a user's infractions",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to look up",
					Required:    true,
				},
			},
		},
		{
			Name:        "warn",
			Description: "Warn a user",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to warn",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "reason",
					Description: "Reason for the warning",
					Required:    false,
				},
			},
		},
		{
			Name:        "unban",
			Description: "Unban a user from MBl network servers",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to unban",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "reason",
					Description: "Reason for the unban",
					Required:    false,
				},
			},
		},
		{
			Name:        "mute",
			Description: "Mute a user in MBl network servers",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to mute",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "duration",
					Description: "Duration of the mute (1h, 30m, 2d, perm)",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "reason",
					Description: "Reason for the mute",
				},
			},
		},
		{
			Name:        "unmute",
			Description: "Unmute a user in MBl network servers",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to mute",
					Required:    true,
				},
			},
		},
		{
			Name:        "extend",
			Description: "Extend a user's mute in MBl network servers",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Type:        discordgo.ApplicationCommandOptionUser,
					Name:        "user",
					Description: "User to extend mute for",
					Required:    true,
				},
				{
					Type:        discordgo.ApplicationCommandOptionString,
					Name:        "duration",
					Description: "Duration to extend the mute by (1h, 30m, 2d)",
					Required:    true,
				},
			},
		},
	}

	for _, command := range botCommands {
		_, err = dg.ApplicationCommandCreate(dg.State.User.ID, "", command)
		if err != nil {
			log.Fatalf("cannot create slash command %s: %v", command.Name, err)
		}
	}

	log.Println("Bot is running. Press Ctrl+C to exit.")
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down.")
}

// Lowkey don't care enough to make this a separate file
func handleInfractionsCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	options := i.ApplicationCommandData().Options
	if len(options) == 0 || options[0].Type != discordgo.ApplicationCommandOptionUser {
		util.RespondWithError(s, i, "Please specify a valid user")
		return
	}

	targetUser := options[0].UserValue(s)
	infractionsUser, err := infractions.GetUserInfractions(targetUser.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to retrieve infractions: "+err.Error())
		return
	}

	// Just gonna stop repeating comments
	member, err := s.GuildMember(i.GuildID, targetUser.ID)
	var displayName string
	if err == nil && member.Nick != "" {
		displayName = member.Nick
	} else {
		displayName = targetUser.Username
	}

	if len(infractionsUser) == 0 {
		embed := &discordgo.MessageEmbed{
			Title:       fmt.Sprintf("Infractions for %s", displayName),
			Description: "No recorded infractions.",
			Color:       0xFFF56C, // Spongebob Yellow
			Timestamp:   time.Now().Format(time.RFC3339),
		}

		err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{embed},
			},
		})
		if err != nil {
			log.Printf("failed to respond to /infractions: %v", err)
		}
		return
	}

	// Build infractions
	var infractionsList []string
	for i, inf := range infractionsUser {
		timestamp := inf.Timestamp.Format("2006-01-02 15:04:05")

		// Get guild name instead of id
		guildName := inf.GuildID
		guild, err := s.Guild(inf.GuildID)
		if err == nil && guild.Name != "" {
			guildName = guild.Name
		}

		infractionsList = append(infractionsList,
			fmt.Sprintf("%d. **%s** on %s in server `%s`\nReason: %s",
				i+1, strings.ToUpper(string(inf.Type)), timestamp, guildName, inf.Reason))
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("Infractions for %s", displayName),
		Color:       0xFFF56C, // Spongebob Yellow
		Description: strings.Join(infractionsList, "\n\n"),
		Timestamp:   time.Now().Format(time.RFC3339),
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	})
	if err != nil {
		log.Printf("failed to respond to /infractions: %v", err)
	}
}
