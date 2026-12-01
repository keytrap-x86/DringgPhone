package org.dringg.app.core

import org.dringg.app.core.domain.CallState
import org.dringg.app.core.handoff.HandoffAction
import org.dringg.app.core.handoff.HandoffFailure
import org.dringg.app.core.handoff.HandoffModel
import org.dringg.app.core.handoff.HandoffOffer
import org.dringg.app.core.handoff.HandoffReply
import org.dringg.app.core.handoff.HandoffSourcePhase
import org.dringg.app.core.handoff.HandoffStatus
import org.dringg.app.core.handoff.HandoffTiming
import org.dringg.app.core.handoff.HandoffWire
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Defects found by the independent verification of 2026-12-01, written as the behaviour the contract requires; fixed and
 * enabled. The desktop model (internal/core/intents/handoff.go, the cancel-409 branch of
 * Result) already behaves this way.
 */
class HandoffKnownDefectsTest {
    /**
     * R3/R4/R7: a cancel answered 409 means the handoff was claimed. The source must follow the claimed path: one bounded
     * claimed wait, then retrieve, and an empty slot is then the neutral TakenOrEnded. Today the 409 only re-arms 15 s while the
     * phase stays Offering and wasClaimed stays false, so the next deadline sends ANOTHER cancel (and again every 15 s until the
     * gateway forgets the record), and the eventual empty slot reads "the other party hung up".
     */
    @Test fun aCancelAnswered409FollowsTheClaimedPath() {
        val r = HoRig()
        r.offered()
        r.clock.advanceSecs(HandoffTiming.GIVE_UP_MS / 1000)
        val cancel = r.only(r.reconcile(), "give-up cancel")
        assertEquals(HandoffAction.Cancel, cancel.action)
        r.reply(cancel, HandoffReply(HandoffStatus.Conflict)) // claimed meanwhile; no listing arrives (sync stalled)
        r.clock.advanceSecs(HandoffTiming.CLAIMED_WAIT_MS / 1000)
        val next = r.reconcile()
        assertTrue("no second cancel after a 409: $next", next.none { it.action == HandoffAction.Cancel })
        assertEquals("bounded: retrieves", HandoffSourcePhase.Retrieving, r.source().phase)
        val id = r.source().retrieveCall!!
        r.call(id.raw, CallState.Active)
        r.clock.advanceSecs(1)
        r.call(id.raw, CallState.Ended)
        r.reconcile()
        assertEquals("a claim happened: neutral outcome", HandoffFailure.TakenOrEnded, r.source().failure)
    }

    /**
     * R9: the caller NUMBER must also lose Unicode Cf/Zl/Zp characters before the offer. Today only Cc is removed
     * (HandoffWire.boundedText), so a number carrying e.g. U+200B or U+202E is posted as is; the gateway's display_text
     * refuses it with 400, which the model reads as a definite rejection: the move fails and the source retrieves at once.
     */
    @Test fun theCallerNumberIsSanitisedLikeTheName() {
        val (_, number) = HandoffModel.partyOf("\"Alice\" <sip:06\u200B12\u202E34@pbx>")
        val body = HandoffWire.offerBody(HandoffOffer("acc_" + "3".repeat(32), listOf("ins_" + "2".repeat(32)), "705", "Alice", number))!!
        assertTrue("no Cf character reaches the gateway: $body", body.none { Character.getType(it) == Character.FORMAT.toInt() })
    }
}
