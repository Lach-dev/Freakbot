package commands

import (
	"FreakBob/config"
	"FreakBob/infractions"
	"FreakBob/util"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func HandleExtendCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	// Check if user has permissions
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check permissions")
		return
	}

	hasPermission := false
	for _, roleID := range member.Roles {
		role, err := s.State.Role(i.GuildID, roleID)
		if err == nil && (role.Permissions&discordgo.PermissionManageRoles != 0 || role.Permissions&discordgo.PermissionAdministrator != 0) {
			hasPermission = true
			break
		}
	}

	if !hasPermission {
		util.RespondWithError(s, i, "You don't have permission to extend mutes")
		return
	}

	// Get options
	options := i.ApplicationCommandData().Options
	if len(options) < 2 {
		util.RespondWithError(s, i, "Please specify a user and duration to extend")
		return
	}

	userOption := options[0]
	durationOption := options[1]

	if userOption.Type != discordgo.ApplicationCommandOptionUser || durationOption.Type != discordgo.ApplicationCommandOptionString {
		util.RespondWithError(s, i, "Invalid user or duration specified")
		return
	}

	targetUser := userOption.UserValue(s)
	targetUserID := targetUser.ID
	durationStr := durationOption.StringValue()

	// Parse duration to extend
	extensionDuration, err := parseDuration(durationStr)
	if err != nil {
		util.RespondWithError(s, i, "Invalid duration format. Use formats like '1h', '30m', '2d'")
		return
	}

	if extensionDuration == 0 {
		util.RespondWithError(s, i, "Cannot extend to permanent mute. Use /mute instead")
		return
	}

	// Check if user is currently muted
	activeMute, err := infractions.GetActiveMute(targetUserID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check mute status: "+err.Error())
		return
	}

	if activeMute == nil {
		util.RespondWithError(s, i, "User is not currently muted")
		return
	}

	// Get display name
	member2, err := s.GuildMember(i.GuildID, targetUserID)
	var displayName string
	if err == nil && member2.Nick != "" {
		displayName = member2.Nick
	} else {
		displayName = targetUser.Username
	}

	// Calculate new expiration
	var newExpiresAt time.Time
	if activeMute.ExpiresAt.Year() == 9999 {
		// Currently permanent, can't extend
		util.RespondWithError(s, i, "User has a permanent mute. Cannot extend permanent mutes")
		return
	}

	newExpiresAt = activeMute.ExpiresAt.Add(extensionDuration)

	// Update mute expiration in DB
	if err := infractions.ExtendMute(targetUserID, newExpiresAt); err != nil {
		util.RespondWithError(s, i, "Failed to extend mute: "+err.Error())
		return
	}

	timeRemaining := time.Until(newExpiresAt).Round(time.Minute)
	embed := &discordgo.MessageEmbed{
		Title:       "Mute Extended",
		Description: fmt.Sprintf("%s's mute has been extended by %s.\nNew expiration: <t:%d:F>\nTime remaining: %s", displayName, durationStr, newExpiresAt.Unix(), timeRemaining),
		Color:       0xFF8C00, // orange ?
		Timestamp:   time.Now().Format(time.RFC3339),
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	})
	if err != nil {
		log.Printf("failed to respond to /extend: %v", err)
	}
}

func HandleMuteCommand(s *discordgo.Session, i *discordgo.InteractionCreate, config *config.Config) {
	// Check if user has permissions
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check permissions")
		return
	}

	hasPermission := false
	for _, roleID := range member.Roles {
		role, err := s.State.Role(i.GuildID, roleID)
		if err == nil && (role.Permissions&discordgo.PermissionManageRoles != 0 || role.Permissions&discordgo.PermissionAdministrator != 0) {
			hasPermission = true
			break
		}
	}

	if !hasPermission {
		util.RespondWithError(s, i, "You don't have permission to mute members")
		return
	}

	// Get options
	options := i.ApplicationCommandData().Options
	if len(options) < 2 {
		util.RespondWithError(s, i, "Please specify a user and duration")
		return
	}

	userOption := options[0]
	durationOption := options[1]

	if userOption.Type != discordgo.ApplicationCommandOptionUser || durationOption.Type != discordgo.ApplicationCommandOptionString {
		util.RespondWithError(s, i, "Invalid user or duration specified")
		return
	}

	targetUser := userOption.UserValue(s)
	targetUserID := targetUser.ID
	durationStr := durationOption.StringValue()

	// Parse duration
	duration, err := parseDuration(durationStr)
	if err != nil {
		util.RespondWithError(s, i, "Invalid duration format. Use formats like '1h', '30m', '2d', perm ")
		return
	}

	reason := "Muted via slash command"
	if len(options) > 2 && options[2].Type == discordgo.ApplicationCommandOptionString {
		reason = options[2].StringValue()
	}

	// Get display name
	member2, err := s.GuildMember(i.GuildID, targetUserID)
	var displayName string
	if err == nil && member2.Nick != "" {
		displayName = member2.Nick
	} else {
		displayName = targetUser.Username
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Processing mute across all servers...",
		},
	})
	if err != nil {
		log.Printf("failed to respond to /mute: %v", err)
		return
	}

	var mutedServers []string
	var failedServers []string
	var mutedServerNames []string

	// Mute in current server
	err = muteUserInServer(s, i.GuildID, targetUserID, config)
	if err != nil {
		log.Printf("Failed to mute user in server %s: %v", i.GuildID, err)
		failedServers = append(failedServers, i.GuildID)
	} else {
		mutedServers = append(mutedServers, i.GuildID)
		currentGuild, err := s.Guild(i.GuildID)
		if err == nil && currentGuild.Name != "" {
			mutedServerNames = append(mutedServerNames, currentGuild.Name)
		} else {
			mutedServerNames = append(mutedServerNames, i.GuildID)
		}
	}

	// Mute in other servers
	for _, server := range config.Servers {
		if server.GuildID == i.GuildID {
			continue
		}

		err = muteUserInServer(s, server.GuildID, targetUserID, config)
		if err != nil {
			log.Printf("Failed to mute user in server %s: %v", server.GuildID, err)
			failedServers = append(failedServers, server.GuildID)
		} else {
			mutedServers = append(mutedServers, server.GuildID)
			guild, err := s.Guild(server.GuildID)
			if err == nil && guild.Name != "" {
				mutedServerNames = append(mutedServerNames, guild.Name)
			} else {
				mutedServerNames = append(mutedServerNames, server.GuildID)
			}
		}
	}

	// mute in MC server
	err = MuteUserInMC(s, displayName, durationStr, config)
	if err != nil {
		log.Printf("Failed to mute user in MC server: %v", err)
	}

	// Record infraction, mute expiration
	if len(mutedServers) > 0 {
		enhancedReason := fmt.Sprintf("%s (Duration: %s)", reason, durationStr)

		infraction := infractions.Infraction{
			UserID:      targetUserID,
			GuildID:     i.GuildID,
			ModeratorID: i.Member.User.ID,
			Type:        infractions.InfractionMute,
			Reason:      enhancedReason,
			Timestamp:   time.Now(),
		}
		if err := infractions.RecordInfraction(infraction); err != nil {
			log.Printf("Failed to record infraction: %v", err)
		}

		// expiry in DB
		var expiresAt time.Time
		if duration == 0 {
			// Infinite mute, just go far as fuck into the future
			expiresAt = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
		} else {
			expiresAt = time.Now().Add(duration)
		}

		if err := infractions.StoreMute(targetUserID, mutedServers, expiresAt); err != nil {
			log.Printf("Failed to store mute expiration: %v", err)
		}
	}

	var message string
	if len(mutedServers) == 0 {
		message = fmt.Sprintf("Failed to mute %s in any servers", displayName)
	} else {
		message = fmt.Sprintf("%s has been muted for %s", displayName, durationStr)
		if len(mutedServers) > 1 {
			message += fmt.Sprintf(" in %d server(s)", len(mutedServers))
		}
		message += fmt.Sprintf(".\n**Reason:** %s", reason)
	}

	if len(failedServers) > 0 {
		message += fmt.Sprintf("\nFailed to mute in %d server(s).", len(failedServers))
	}

	color := 0xFF8C00 // Dark orange for mute
	if len(mutedServers) == 0 {
		color = 0xFF0000 // Red for failure :(
	}

	embed := &discordgo.MessageEmbed{
		Title:       "User Muted",
		Description: message,
		Color:       color,
		Timestamp:   time.Now().Format(time.RFC3339),
	}
	util.EditResponseEmbed(s, i, embed)
}

func HandleUnmuteCommand(s *discordgo.Session, i *discordgo.InteractionCreate, config *config.Config) {
	// Check if user has permissions
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check permissions")
		return
	}

	hasPermission := false
	for _, roleID := range member.Roles {
		role, err := s.State.Role(i.GuildID, roleID)
		if err == nil && (role.Permissions&discordgo.PermissionManageRoles != 0 || role.Permissions&discordgo.PermissionAdministrator != 0) {
			hasPermission = true
			break
		}
	}

	if !hasPermission {
		util.RespondWithError(s, i, "You don't have permission to mute members")
		return
	}

	// Get options
	options := i.ApplicationCommandData().Options
	if len(options) < 1 {
		util.RespondWithError(s, i, "Please specify a user")
		return
	}

	userOption := options[0]

	if userOption.Type != discordgo.ApplicationCommandOptionUser {
		util.RespondWithError(s, i, "Invalid user")
		return
	}

	targetUser := userOption.UserValue(s)
	targetUserID := targetUser.ID

	member2, err := s.GuildMember(i.GuildID, targetUserID)
	var displayName string
	if err == nil && member2.Nick != "" {
		displayName = member2.Nick
	} else {
		displayName = targetUser.Username
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Processing mute across all servers...",
		},
	})
	if err != nil {
		log.Printf("failed to respond to /unmute: %v", err)
		return
	}

	//actual unmute logic here
	var unmutedServers []string
	var failedServers []string
	var unmutedServerNames []string

	// Unmute in current server
	err = unmuteUserInServer(s, i.GuildID, targetUserID, config)
	if err != nil {
		log.Printf("Failed to unmute user in server %s: %v", i.GuildID, err)
		failedServers = append(failedServers, i.GuildID)
	} else {
		unmutedServers = append(unmutedServers, i.GuildID)
		currentGuild, err := s.Guild(i.GuildID)
		if err == nil && currentGuild.Name != "" {
			unmutedServerNames = append(unmutedServerNames, currentGuild.Name)
		} else {
			unmutedServerNames = append(unmutedServerNames, i.GuildID)
		}
	}

	// Unmute in other servers
	for _, server := range config.Servers {
		if server.GuildID == i.GuildID {
			continue
		}

		err = unmuteUserInServer(s, server.GuildID, targetUserID, config)
		if err != nil {
			log.Printf("Failed to unmute user in server %s: %v", server.GuildID, err)
			failedServers = append(failedServers, server.GuildID)
		} else {
			unmutedServers = append(unmutedServers, server.GuildID)
			guild, err := s.Guild(server.GuildID)
			if err == nil && guild.Name != "" {
				unmutedServerNames = append(unmutedServerNames, guild.Name)
			} else {
				unmutedServerNames = append(unmutedServerNames, server.GuildID)
			}
		}
	}

	err = MuteUserInMC(s, displayName, "", config)
	if err != nil {
		log.Printf("Failed to unmute user in MC server: %v", err)
	}

	// Remove from DB
	if err := infractions.RemoveMute(targetUserID); err != nil {
		log.Printf("Failed to remove mute from database: %v", err)
	}

	embed := &discordgo.MessageEmbed{
		Title:       "User Unmuted",
		Description: fmt.Sprintf("%s has been unmuted.", displayName),
		Color:       0x00FF00, // Green
		Timestamp:   time.Now().Format(time.RFC3339),
	}
	util.EditResponseEmbed(s, i, embed)
}

func muteUserInServer(s *discordgo.Session, guildID, userID string, config *config.Config) error {
	// Find muted role for server
	var mutedRoleID string
	for _, server := range config.Servers {
		if server.GuildID == guildID {
			mutedRoleID = server.MutedRoleID
			break
		}
	}

	if mutedRoleID == "" {
		return fmt.Errorf("no muted role configured for server %s", guildID)
	}

	return s.GuildMemberRoleAdd(guildID, userID, mutedRoleID)
}

func unmuteUserInServer(s *discordgo.Session, guildID, userID string, config *config.Config) error {
	// Find muted role for server
	var mutedRoleID string
	for _, server := range config.Servers {
		if server.GuildID == guildID {
			mutedRoleID = server.MutedRoleID
			break
		}
	}

	if mutedRoleID == "" {
		return fmt.Errorf("no muted role configured for server %s", guildID)
	}

	return s.GuildMemberRoleRemove(guildID, userID, mutedRoleID)
}

func parseDuration(durationStr string) (time.Duration, error) {
	durationStr = strings.ToLower(strings.TrimSpace(durationStr))

	// Handle infinite/perm mute
	if durationStr == "permanent" || durationStr == "perm" || durationStr == "infinite" || durationStr == "inf" || durationStr == "forever" {
		return time.Duration(0), nil // Use 0 to represent infinite
	}

	// Handle days (d) and weeks (w)
	if strings.HasSuffix(durationStr, "d") {
		daysStr := strings.TrimSuffix(durationStr, "d")
		days, err := strconv.Atoi(daysStr)
		if err != nil {
			return 0, fmt.Errorf("invalid day duration: %v", err)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}

	if strings.HasSuffix(durationStr, "w") {
		weeksStr := strings.TrimSuffix(durationStr, "w")
		weeks, err := strconv.Atoi(weeksStr)
		if err != nil {
			return 0, fmt.Errorf("invalid week duration: %v", err)
		}
		return time.Duration(weeks) * 7 * 24 * time.Hour, nil
	}

	// Handle standard Go-style durations like "1h", "30m", "1h30m"
	if strings.ContainsAny(durationStr, "hms") {
		return time.ParseDuration(durationStr)
	}

	// Plain numbers = minutes
	if minutes, err := strconv.Atoi(durationStr); err == nil {
		return time.Duration(minutes) * time.Minute, nil
	}

	return 0, fmt.Errorf("invalid duration format")
}

func MuteUserInMC(s *discordgo.Session, ign string, length string, config *config.Config) error {
	ch, err := s.Channel(config.Discord.SRVChannelID)
	if err != nil {
		return fmt.Errorf("channel fetch failed: %w", err)
	}
	_, err = s.ChannelMessageSend(ch.ID, fmt.Sprintf("essentials:mute %s %s", ign, length))
	if err != nil {
		return err
	}
	return nil
}

// CheckExpiredMutes should be called often to unmute expired users
func CheckExpiredMutes(s *discordgo.Session, config *config.Config) {
	expiredMutes, err := infractions.GetExpiredMutes()
	if err != nil {
		log.Printf("Failed to get expired mutes: %v", err)
		return
	}

	for _, mute := range expiredMutes {
		log.Printf("Auto-unmuting user %s", mute.UserID)

		for _, serverID := range mute.ServerIDs {
			err := unmuteUserInServer(s, serverID, mute.UserID, config)
			if err != nil {
				log.Printf("Failed to auto-unmute user %s in server %s: %v", mute.UserID, serverID, err)
			}
		}

		// Remove from DB
		if err := infractions.RemoveMute(mute.UserID); err != nil {
			log.Printf("Failed to remove mute from database: %v", err)
		}
	}
}
