(function(root){
    const LIMIT=200;
    function retain(items,direction){
        const pending=items.filter(item=>item.sending || item.failed).slice(-LIMIT);
        const messages=items.filter(item=>!item.sending && !item.failed);
        const size=Math.max(0,LIMIT-pending.length);
        const overflow=messages.length>size;
        return {
            items:(size ? (direction==='older'?messages.slice(0,size):messages.slice(-size)) : []).concat(pending),
            older:overflow && direction!=='older', newer:overflow && direction==='older',
        };
    }
    function pending(item){return item.sending || item.failed;}
    const historyMethods={
        sortMessages(){
            const saved=this.msgList.filter(item=>!pending(item));
            const ordered=saved.filter(item=>item.id).sort((a,b)=>a.id-b.id);
            let index=0;
            // Keep local notices in place and pending sends at the end.
            this.msgList=saved.map(item=>item.id ? ordered[index++] : item).concat(this.msgList.filter(pending));
        },
        trimMessages(direction){
            const cache=retain(this.msgList,direction);
            this.msgList=cache.items;
            if(cache.older) this.showLoadMore=true;
            if(cache.newer){
                this.hasNewer=true;
                const saved=this.msgList.filter(item=>item.id && !pending(item));
                if(saved.length) this.newerCursor=Math.min(saved[saved.length-1].id,this.newerCursor || Infinity);
            }
        },
        historyPage(visitorId,direction){
            const {page,pagesize}=this.messages;
            const params={page,pagesize,skip_count:1,visitor_id:visitorId};
            const newer=direction==='newer';
            const latest=!newer && page===1;
            const saved=this.msgList.filter(item=>!pending(item));
            const persisted=saved.filter(item=>item.id);
            if(persisted.length){
                if(newer) params.after_id=this.newerCursor || persisted[persisted.length-1].id;
                else if(!latest) params.before_id=persisted[0].id;
            }
            // A latest-page reload replaces only the snapshot taken before the request.
            return {params,newer,latest,version:this.newerVersion,previous:latest ? new Set(saved) : null};
        },
        mergeHistory({params,newer,latest,version,previous},rows){
            if(latest){
                this.msgList=this.msgList.filter(item=>!previous.has(item));
                this.newerCursor=0;
            }
            const seen=new Set(this.msgList.filter(item=>item.id).map(item=>item.id));
            for(const item of rows){
                if(latest || newer) this.newerCursor=Math.max(this.newerCursor || 0,item.id);
                if(seen.has(item.id)) continue;
                seen.add(item.id);
                item.is_kefu=item.mes_type==='kefu';
                item.avator=item.is_kefu ? item.kefu_avator : item.visitor_avator;
                item.time=item.create_time;
                this.formatHistoryItem(item);
                this.msgList.push(item);
            }
            if(!newer){
                this.showLoadMore=rows.length>=params.pagesize;
                this.messages.page=params.page+1;
            }
            this.sortMessages();
            this.trimMessages(newer || latest ? 'newer' : 'older');
            if(latest || newer){
                this.hasNewer=(newer && rows.length>=params.pagesize) || version!==this.newerVersion ||
                    this.msgList.some(item=>item.id>this.newerCursor);
            }
            if(latest) this.scrollBottom(true);
        },
        scrollBottom(force){
            if(force!==true && (!this.listAtBottom || this.hasNewer)) return;
            this.$nextTick(()=>{
                if(this.$refs && this.$refs.messageList) this.$refs.messageList.toBottom();
            });
        },
        getNewerMessages(){
            if(this.newerCursor===0) this.showLatestMessages();
            else this.getHistoryMessage('newer');
        },
        showLatestMessages(){
            this.messages.page=1;
            this.historyLoading=false;
            this.listAtBottom=true;
            this.getHistoryMessage();
        },
    };
    function visibleRange(heights,scrollTop,height,overscan=4){
        let first=0,offset=0;
        while(first<heights.length && offset+heights[first]<=scrollTop){offset+=heights[first++];}
        let end=first,total=offset;
        while(end<heights.length && total<scrollTop+height){total+=heights[end++];}
        const start=Math.max(0,first-overscan);
        end=Math.min(heights.length,end+overscan);
        let top=offset,bottom=0;
        for(let i=start;i<first;i++) top-=heights[i];
        for(let i=end;i<heights.length;i++) bottom+=heights[i];
        return {start,end,top,bottom};
    }
    const component={
        props:{items:{type:Array,required:true},older:Boolean,newer:Boolean,loading:Boolean,inbox:Boolean},
        data(){return {range:{start:0,end:20,top:0,bottom:0}};},
        created(){
            this._sizes=new Map(); this._keys=new WeakMap(); this._sequence=0;
            this._observed=new Set(); this._anchor=null; this._bottom=!this.inbox;
            this._frame=0; this._settle=0; this._restoring=false; this._dead=false; this._edge='';
        },
        mounted(){
            if(typeof ResizeObserver!=='undefined'){
                this._observer=new ResizeObserver(()=>this.schedule());
                this._observer.observe(this.$el);
            }
            this.$el.addEventListener('scroll',this.onScroll,{passive:true});
            this.$el.addEventListener('wheel',this.interact,{passive:true});
            this.$el.addEventListener('touchstart',this.interact,{passive:true});
            this.$el.addEventListener('keydown',this.interact);
            this.$el.addEventListener('load',this.onResize,true);
            window.addEventListener('resize',this.onResize);
            this.schedule();
        },
        beforeDestroy(){
            this._dead=true; cancelAnimationFrame(this._frame);cancelAnimationFrame(this._settle);
            if(this._observer){this._observer.disconnect();}
            this.$el.removeEventListener('scroll',this.onScroll);
            this.$el.removeEventListener('wheel',this.interact);
            this.$el.removeEventListener('touchstart',this.interact);
            this.$el.removeEventListener('keydown',this.interact);
            this.$el.removeEventListener('load',this.onResize,true);
            window.removeEventListener('resize',this.onResize);
            this._sizes.clear(); this._observed.clear();
        },
        watch:{
            items(){
                const keys=new Set(this.items.map(this.key));
                for(const key of this._sizes.keys()){if(!keys.has(key)){this._sizes.delete(key);}}
                this.schedule();
            },
            older(){this.schedule();},
            newer(){this.schedule();},
        },
        updated(){this.schedule();},
        methods:{
            key(item){
                if(this.inbox) return 'v'+item.uid;
                if(item.id){return 'm'+item.id;}
                if(!this._keys.has(item)){this._keys.set(item,'n'+(++this._sequence));}
                return this._keys.get(item);
            },
            heights(){return this.items.map(item=>this._sizes.get(this.key(item)) || (this.inbox ? 68 : 80));},
            rowsStart(){
                const padding=this.inbox ? 0 : parseFloat(root.getComputedStyle(this.$el).paddingTop);
                return padding+(this.older ? this.$el.querySelector('.chat-window-action')?.offsetHeight || 32 : 0);
            },
            rows(){return Array.from(this.$el.querySelectorAll('[data-chat-row]'));},
            visibleID(){
                const box=this.$el.getBoundingClientRect(); let id=0;
                for(const row of this.rows()){
                    const rect=row.getBoundingClientRect();
                    if(rect.bottom>box.top && rect.top<box.bottom){id=Math.max(id,Number(row.dataset.messageId)||0);}
                }
                return id;
            },
            remember(){
                if(this.inbox && this.$el.scrollTop<=1){this._anchor=null;return;}
                const box=this.$el.getBoundingClientRect();
                const rows=this.rows();
                const row=rows.find(row=>{const rect=row.getBoundingClientRect();return rect.top>=box.top && rect.top<box.bottom;}) || rows.find(row=>{const rect=row.getBoundingClientRect();return rect.bottom>box.top && rect.top<box.bottom;});
                if(row){this._anchor={key:row.dataset.chatRow,offset:row.getBoundingClientRect().top-box.top};return;}
                const heights=this.heights(),header=this.rowsStart();
                const range=visibleRange(heights,Math.max(0,this.$el.scrollTop-header),this.$el.clientHeight,0);
                const item=this.items[range.start];
                this._anchor=item?{key:this.key(item),offset:this.$el.clientTop+header+range.top-this.$el.scrollTop}:null;
            },
            interact(event){
                if(event.type==='keydown' && !['ArrowUp','ArrowDown','PageUp','PageDown','Home','End',' '].includes(event.key)){return;}
                cancelAnimationFrame(this._settle);this._restoring=false;
            },
            request(direction){
                if(this.loading){return;}
                if(direction!=='latest'){this._restoring=false;this._bottom=false;this.remember();}
                this.$emit(direction);
            },
            onResize(){this.schedule();},
            onScroll(){
                // A drag in the inbox can outrun the previous layout's animation frame.
                if(this._dead || (this._restoring && !this.inbox)){return;}
                this._bottom=!this.inbox && this.$el.scrollHeight-this.$el.clientHeight-this.$el.scrollTop<32 && !this.newer;
                this.remember(); this.updateRange(); this.publish();
                const bottom=this.$el.scrollHeight-this.$el.clientHeight-this.$el.scrollTop<60;
                if(!bottom){this._edge='';return;}
                // Build the signature only at an edge that can actually load a page.
                if(!this.newer || this.loading || !this.items.length) return;
                const edge=this.items.map(this.key).join(',');
                if(edge!==this._edge){this._edge=edge;this.request('newer');}
            },
            updateRange(heights=this.heights()){
                const next=visibleRange(heights,Math.max(0,this.$el.scrollTop-this.rowsStart()),this.$el.clientHeight||600);
                if(Object.keys(next).some(key=>next[key]!==this.range[key])){this.range=next;return true;}
                return false;
            },
            schedule(){
                if(this._dead || this._frame){return;}
                this._frame=requestAnimationFrame(()=>{this._frame=0;this.measure();});
            },
            measure(){
                if(this._dead || !this.$el.clientHeight){return;}
                cancelAnimationFrame(this._settle);this._restoring=true;
                const rows=this.rows();
                const current=new Set(rows);
                if(this._observer){
                    for(const row of this._observed){if(!current.has(row)){this._observer.unobserve(row);}}
                    for(const row of current){if(!this._observed.has(row)){this._observer.observe(row);}}
                    this._observed=current;
                }
                for(const row of rows){this._sizes.set(row.dataset.chatRow,Math.max(1,row.getBoundingClientRect().height));}
                const heights=this.heights();
                let target=this.$el.scrollTop;
                if(this._bottom){
                    target=this.$el.scrollHeight-this.$el.clientHeight;
                }else if(this._anchor){
                    const index=this.items.findIndex(item=>this.key(item)===this._anchor.key);
                    if(index>=0){target=this.$el.clientTop+this.rowsStart()+heights.slice(0,index).reduce((a,b)=>a+b,0)-this._anchor.offset;}
                }
                target=Math.max(0,Math.min(target,this.$el.scrollHeight-this.$el.clientHeight));
                // Reassigning the same offset can cancel WebView momentum scrolling.
                if(Math.abs(this.$el.scrollTop-target)>1){this.$el.scrollTop=target;}
                if(this.updateRange(heights)){return;}
                this._settle=requestAnimationFrame(()=>{
                    this._restoring=false;this.remember();this.publish();
                });
            },
            publish(){if(!this.inbox) this.$emit('position',{bottom:this._bottom,lastVisibleId:this.visibleID()});},
            toBottom(){this._bottom=true;this._anchor=null;this._restoring=true;this.schedule();},
        },
        render(h){
            const button=(text,event)=>h('button',{attrs:{type:'button',disabled:this.loading},class:['chat-window-action',event==='latest'?'chat-window-latest':''],on:{click:()=>this.request(event)}},[text]);
            const nodes=[];
            if(this.older){nodes.push(button(this.loading?'正在加载…':'查看更早消息','older'));}
            nodes.push(h('div',{style:{height:this.range.top+'px'},attrs:{'aria-hidden':'true'}}));
            for(const item of this.items.slice(this.range.start,this.range.end)){
                nodes.push(h('div',{key:this.key(item),class:'chat-window-row',attrs:{'data-chat-row':this.key(item),'data-message-id':item.id||''}},this.$scopedSlots.default({item})));
            }
            nodes.push(h('div',{style:{height:this.range.bottom+'px'},attrs:{'aria-hidden':'true'}}));
            if(this.newer){nodes.push(button('加载较新消息','newer'),button('有新消息，回到底部','latest'));}
            return h('div',{class:'chat-window',attrs:{tabindex:0,'aria-label':this.inbox?'在线访客':'聊天记录','data-message-count':this.inbox?undefined:this.items.length}},nodes);
        },
    };
    const api={retain,visibleRange,component,historyMethods};
    if(typeof module!=='undefined' && module.exports){module.exports=api;}
    root.ChatWindow=api;
    if(root.Vue){root.Vue.component('chat-window',component);}
})(typeof window!=='undefined'?window:globalThis);
