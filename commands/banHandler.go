package commands

import (
	"FreakBob/config"
	"FreakBob/infractions"
	"FreakBob/util"
	"fmt"
	"github.com/bwmarrin/discordgo"
	"log"
	"strings"
	"time"
)

func HandleBanCommand(s *discordgo.Session, i *discordgo.InteractionCreate, config *config.Config) {
	// Check if user has permissions
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check permissions")
		return
	}

	hasPermission := false
	for _, roleID := range member.Roles {
		role, err := s.State.Role(i.GuildID, roleID)
		if err == nil && (role.Permissions&discordgo.PermissionBanMembers != 0 || role.Permissions&discordgo.PermissionAdministrator != 0) {
			hasPermission = true
			break
		}
	}

	if !hasPermission {
		util.RespondWithError(s, i, "You don't have permission to ban members")
		return
	}

	// Get the user option
	options := i.ApplicationCommandData().Options
	if len(options) == 0 {
		util.RespondWithError(s, i, "Please specify a user to ban")
		return
	}

	userOption := options[0]
	if userOption.Type != discordgo.ApplicationCommandOptionUser {
		util.RespondWithError(s, i, "Invalid user specified")
		return
	}

	targetUser := userOption.UserValue(s)
	targetUserID := targetUser.ID
	reason := "Banned via slash command"
	if len(options) > 1 && options[1].Type == discordgo.ApplicationCommandOptionString {
		reason = options[1].StringValue()
	}
	// Get the member object for the target user, need for display name
	member2, err := s.GuildMember(i.GuildID, targetUserID)
	var displayName string
	if err == nil && member2.Nick != "" {
		displayName = member2.Nick
	} else {
		displayName = targetUser.Username
	}

	// Initial ack
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Processing ban across all servers...",
		},
	})
	if err != nil {
		log.Printf("failed to respond to /ban: %v", err)
		return
	}

	// Ban from current server
	err = s.GuildBanCreateWithReason(i.GuildID, targetUserID, reason, 0)
	if err != nil {
		util.EditResponse(s, i, "Failed to ban user in the current server: "+err.Error())
		return
	}

	// Ban from all other servers
	var bannedServers []string
	bannedServers = append(bannedServers, i.GuildID) // Add current server
	var failedServers []string
	var bannedServerNames []string

	// Get guild name
	currentGuild, err := s.Guild(i.GuildID)
	if err == nil && currentGuild.Name != "" {
		bannedServerNames = append(bannedServerNames, currentGuild.Name)
	} else {
		bannedServerNames = append(bannedServerNames, i.GuildID)
	}

	for _, server := range config.Servers {
		// Skip the current server since we already banned there (maybe just don't ban the first time???)
		if server.GuildID == i.GuildID {
			continue
		}

		// Check if bot has permissions
		err = s.GuildBanCreateWithReason(server.GuildID, targetUserID, reason, 0)
		if err != nil {
			log.Printf("Failed to ban user in server %s: %v", server.GuildID, err)
			failedServers = append(failedServers, server.GuildID)
		} else {
			bannedServers = append(bannedServers, server.GuildID)

			// Get guild name for DB
			guild, err := s.Guild(server.GuildID)
			if err == nil && guild.Name != "" {
				bannedServerNames = append(bannedServerNames, guild.Name)
			} else {
				bannedServerNames = append(bannedServerNames, server.GuildID)
			}
		}
	}

	// ban in MC server
	err = BanUserInMC(s, displayName, config)
	if err != nil {
		log.Printf("Failed to mute user in MC server: %v", err)
	}

	enhancedReason := reason // I might be stupid
	if len(bannedServers) > 1 {
		enhancedReason = fmt.Sprintf("%s", reason)
	}

	// Single infraction (Used to be one per server)
	infraction := infractions.Infraction{
		UserID:      targetUserID,
		GuildID:     i.GuildID,
		ModeratorID: i.Member.User.ID,
		Type:        infractions.InfractionBan,
		Reason:      enhancedReason,
		Timestamp:   time.Now(),
	}
	if err := infractions.RecordInfraction(infraction); err != nil {
		log.Printf("Failed to record infraction: %v", err)
	}

	// Update response with results
	message := fmt.Sprintf("%s has been banned from this server", displayName)
	if len(bannedServers) > 1 {
		message += fmt.Sprintf(" and %d other server(s)", len(bannedServers)-1)
	}
	message += fmt.Sprintf(".\n**Reason:** %s", reason)

	if len(failedServers) > 0 {
		message += fmt.Sprintf("\nFailed to ban in %d server(s).", len(failedServers))
	}
	embed := &discordgo.MessageEmbed{
		Title:       "User Banned",
		Description: message,
		Color:       0xFF0000, // Red
		Timestamp:   time.Now().Format(time.RFC3339),
	}
	util.EditResponseEmbed(s, i, embed)
}

func HandleUnbanCommand(s *discordgo.Session, i *discordgo.InteractionCreate, config *config.Config) {
	// Check if user has permissions
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check permissions")
		return
	}

	hasPermission := false
	for _, roleID := range member.Roles {
		role, err := s.State.Role(i.GuildID, roleID)
		if err == nil && (role.Permissions&discordgo.PermissionBanMembers != 0 || role.Permissions&discordgo.PermissionAdministrator != 0) {
			hasPermission = true
			break
		}
	}

	if !hasPermission {
		util.RespondWithError(s, i, "You don't have permission to unban members")
		return
	}

	// Get the user option
	options := i.ApplicationCommandData().Options
	if len(options) == 0 {
		util.RespondWithError(s, i, "Please specify a user to unban")
		return
	}

	userOption := options[0]
	if userOption.Type != discordgo.ApplicationCommandOptionUser {
		util.RespondWithError(s, i, "Invalid user specified")
		return
	}

	targetUser := userOption.UserValue(s)
	targetUserID := targetUser.ID

	// Get reason if provided
	reason := "Unbanned via slash command"
	if len(options) > 1 && options[1].Type == discordgo.ApplicationCommandOptionString {
		reason = options[1].StringValue()
	}

	// Initial ack
	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Processing unban across all servers...",
		},
	})
	if err != nil {
		log.Printf("failed to respond to /unban: %v", err)
		return
	}

	var unbannedServers []string
	var failedServers []string
	var unbannedServerNames []string

	// Attempt to unban from current server
	err = s.GuildBanDelete(i.GuildID, targetUserID)
	if err != nil {
		log.Printf("Failed to unban user in server %s: %v", i.GuildID, err)
		failedServers = append(failedServers, i.GuildID)
		// Continue
	} else {
		unbannedServers = append(unbannedServers, i.GuildID)

		// Get current guild name
		currentGuild, err := s.Guild(i.GuildID)
		if err == nil && currentGuild.Name != "" {
			unbannedServerNames = append(unbannedServerNames, currentGuild.Name)
		} else {
			unbannedServerNames = append(unbannedServerNames, i.GuildID)
		}
	}

	// Do other servers
	for _, server := range config.Servers {
		if server.GuildID == i.GuildID {
			continue
		}

		// Attempt to unban in this server
		err = s.GuildBanDelete(server.GuildID, targetUserID)
		if err != nil {
			log.Printf("Failed to unban user in server %s: %v", server.GuildID, err)
			failedServers = append(failedServers, server.GuildID)
		} else {
			unbannedServers = append(unbannedServers, server.GuildID)

			// Get guild name for DB
			guild, err := s.Guild(server.GuildID)
			if err == nil && guild.Name != "" {
				unbannedServerNames = append(unbannedServerNames, guild.Name)
			} else {
				unbannedServerNames = append(unbannedServerNames, server.GuildID)
			}
		}
	}

	if len(unbannedServers) > 0 {
		enhancedReason := reason
		if len(unbannedServers) > 1 {
			enhancedReason = fmt.Sprintf("%s (Cross-server unban: %s)", reason, strings.Join(unbannedServerNames, ", "))
		}

		infraction := infractions.Infraction{
			UserID:      targetUserID,
			GuildID:     i.GuildID,
			ModeratorID: i.Member.User.ID,
			Type:        infractions.InfractionUnban,
			Reason:      enhancedReason,
			Timestamp:   time.Now(),
		}
		if err := infractions.RecordInfraction(infraction); err != nil {
			log.Printf("Failed to record infraction: %v", err)
		}
	}

	displayName := targetUser.Username // Fallback to username
	var message string

	// unban in MC server
	err = UnbanUserInMC(s, displayName, config)
	if err != nil {
		log.Printf("Failed to mute user in MC server: %v", err)
	}

	if len(unbannedServers) == 0 {
		message = fmt.Sprintf("Unable to unban %s from any servers. The user may not be banned.", displayName)
	} else {
		message = fmt.Sprintf("%s has been unbanned from %d server(s)", displayName, len(unbannedServers))
		if len(unbannedServerNames) > 0 {
			message += fmt.Sprintf(": %s", strings.Join(unbannedServerNames, ", "))
		}
		message += fmt.Sprintf(".\n**Reason:** %s", reason)
	}

	if len(failedServers) > 0 {
		message += fmt.Sprintf("\nFailed to unban in %d server(s).", len(failedServers))
	}

	// Set color based on success/failure (yeah im cool as hell)
	color := 0x00FF00 // Green by default
	if len(unbannedServers) == 0 {
		color = 0xFFA500 // Orange for failure
	} else if len(failedServers) > 0 {
		color = 0xFFFF00 // Yellow for partial success
	}

	embed := &discordgo.MessageEmbed{
		Title:       "Unban Results",
		Description: message,
		Color:       color,
		Timestamp:   time.Now().Format(time.RFC3339),
	}
	util.EditResponseEmbed(s, i, embed)
}

func BanUserInMC(s *discordgo.Session, ign string, config *config.Config) error {
	ch, err := s.Channel(config.Discord.SRVChannelID)
	if err != nil {
		return fmt.Errorf("channel fetch failed: %w", err)
	}
	_, err = s.ChannelMessageSend(ch.ID, fmt.Sprintf("ban %s", ign))
	if err != nil {
		return err
	}
	return nil
}

func UnbanUserInMC(s *discordgo.Session, ign string, config *config.Config) error {
	ch, err := s.Channel(config.Discord.SRVChannelID)
	if err != nil {
		return fmt.Errorf("channel fetch failed: %w", err)
	}
	_, err = s.ChannelMessageSend(ch.ID, fmt.Sprintf("ban %s", ign))
	if err != nil {
		return err
	}
	return nil
}
