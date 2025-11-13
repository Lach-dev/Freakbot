package commands

import (
	"FreakBob/infractions"
	"FreakBob/util"
	"fmt"
	"github.com/bwmarrin/discordgo"
	"time"
)

func HandleWarnCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	// Check if user has permissions
	member, err := s.GuildMember(i.GuildID, i.Member.User.ID)
	if err != nil {
		util.RespondWithError(s, i, "Failed to check permissions")
		return
	}

	hasPermission := false
	guild, err := s.Guild(i.GuildID)
	if err == nil && guild.OwnerID == i.Member.User.ID {
		hasPermission = true
	}
	// Check role permissions
	if !hasPermission {
		for _, roleID := range member.Roles {
			role, err := s.State.Role(i.GuildID, roleID)
			if err == nil && (role.Permissions&discordgo.PermissionBanMembers != 0 || role.Permissions&discordgo.PermissionAdministrator != 0) {
				hasPermission = true
				break
			}
		}
	}

	if !hasPermission {
		util.RespondWithError(s, i, "You don't have permission to warn members")
		return
	}

	// Get the user option
	options := i.ApplicationCommandData().Options
	if len(options) == 0 {
		util.RespondWithError(s, i, "Please specify a user to warn")
		return
	}

	userOption := options[0]
	if userOption.Type != discordgo.ApplicationCommandOptionUser {
		util.RespondWithError(s, i, "Invalid user specified")
		return
	}

	targetUser := userOption.UserValue(s)
	targetUserID := targetUser.ID

	// Get the member object for the target user, need for display name
	member2, err := s.GuildMember(i.GuildID, targetUserID)
	var displayName string
	if err == nil && member2.Nick != "" {
		displayName = member2.Nick
	} else {
		displayName = targetUser.Username
	}

	reason := "No reason provided"
	if len(options) > 1 && options[1].Type == discordgo.ApplicationCommandOptionString {
		reason = options[1].StringValue()
	}

	// Write to DB
	infraction := infractions.Infraction{
		UserID:      targetUserID,
		GuildID:     i.GuildID,
		ModeratorID: i.Member.User.ID,
		Type:        infractions.InfractionWarn,
		Reason:      reason,
		Timestamp:   time.Now(),
	}

	if err := infractions.RecordInfraction(infraction); err != nil {
		util.RespondWithError(s, i, "Failed to record warning: "+err.Error())
		return
	}

	// Respond
	embed := &discordgo.MessageEmbed{
		Title:       "User Warned",
		Description: fmt.Sprintf("%s has been warned.\n**Reason:** %s", displayName, reason),
		Color:       0xFFF56C, // Spongebob Yellow
		Timestamp:   time.Now().Format(time.RFC3339),
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	})
}
